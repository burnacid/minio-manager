package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/minio/madmin-go/v3"
)

type accessKeyDTO struct {
	AccessKey     string     `json:"accessKey"`
	ParentUser    string     `json:"parentUser"`
	Status        string     `json:"status"`
	Name          string     `json:"name,omitempty"`
	Description   string     `json:"description,omitempty"`
	Expiration    *time.Time `json:"expiration,omitempty"`
	ImpliedPolicy bool       `json:"impliedPolicy"`
	Policy        string     `json:"policy,omitempty"`
}

func normExpiry(t *time.Time) *time.Time {
	if t == nil || t.IsZero() || t.Unix() <= 0 || t.Year() >= 9999 {
		return nil
	}
	return t
}

// listAccessKeys lists keys of ?user=..., or of every user plus yourself when
// user is empty and you are allowed to list users.
func (s *Server) listAccessKeys(w http.ResponseWriter, r *http.Request) {
	se, ctx := conn(r), r.Context()
	targets := []string{}
	if u := r.URL.Query().Get("user"); u != "" {
		targets = append(targets, u)
	} else {
		targets = append(targets, se.AccessKey)
		if users, err := se.Admin.ListUsers(ctx); err == nil {
			for name := range users {
				if name != se.AccessKey {
					targets = append(targets, name)
				}
			}
		}
	}
	out := []accessKeyDTO{}
	for i, u := range targets {
		resp, err := se.Admin.ListServiceAccounts(ctx, u)
		if err != nil {
			if i == 0 {
				fail(w, err)
				return
			}
			continue
		}
		for _, a := range resp.Accounts {
			parent := a.ParentUser
			if parent == "" {
				parent = u
			}
			out = append(out, accessKeyDTO{
				AccessKey: a.AccessKey, ParentUser: parent, Status: a.AccountStatus, Name: a.Name,
				Description: a.Description, Expiration: normExpiry(a.Expiration), ImpliedPolicy: a.ImpliedPolicy,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ParentUser != out[j].ParentUser {
			return out[i].ParentUser < out[j].ParentUser
		}
		return out[i].AccessKey < out[j].AccessKey
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getAccessKey(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	info, err := conn(r).Admin.InfoServiceAccount(r.Context(), key)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, accessKeyDTO{
		AccessKey: key, ParentUser: info.ParentUser, Status: info.AccountStatus, Name: info.Name,
		Description: info.Description, Expiration: normExpiry(info.Expiration), ImpliedPolicy: info.ImpliedPolicy, Policy: info.Policy,
	})
}

// MinIO refuses access key expirations more than 365 days ahead.
const maxKeyLifetime = 365 * 24 * time.Hour

func checkExpiry(w http.ResponseWriter, t *time.Time) bool {
	if t == nil || t.Unix() <= 0 {
		return true
	}
	if t.Before(time.Now()) {
		writeError(w, http.StatusBadRequest, "the expiry date must be in the future")
		return false
	}
	if t.After(time.Now().Add(maxKeyLifetime)) {
		writeError(w, http.StatusBadRequest, "the expiry date can be at most 365 days ahead (MinIO limit); leave it empty for no expiry")
		return false
	}
	return true
}

func validPolicyJSON(p string) (json.RawMessage, bool) {
	p = strings.TrimSpace(p)
	if p == "" {
		return nil, true
	}
	if !json.Valid([]byte(p)) {
		return nil, false
	}
	return json.RawMessage(p), true
}

func (s *Server) createAccessKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TargetUser  string     `json:"targetUser"`
		AccessKey   string     `json:"accessKey"`
		SecretKey   string     `json:"secretKey"`
		Name        string     `json:"name"`
		Description string     `json:"description"`
		Expiration  *time.Time `json:"expiration"`
		Policy      string     `json:"policy"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !checkExpiry(w, req.Expiration) {
		return
	}
	pol, valid := validPolicyJSON(req.Policy)
	if !valid {
		writeError(w, http.StatusBadRequest, "restricting policy is not valid JSON")
		return
	}
	se := conn(r)
	target := strings.TrimSpace(req.TargetUser)
	if target == se.AccessKey {
		target = "" // creating for yourself
	}
	creds, err := se.Admin.AddServiceAccount(r.Context(), madmin.AddServiceAccountReq{
		TargetUser:  target,
		AccessKey:   strings.TrimSpace(req.AccessKey),
		SecretKey:   req.SecretKey,
		Name:        req.Name,
		Description: req.Description,
		Expiration:  req.Expiration,
		Policy:      pol,
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"accessKey": creds.AccessKey, "secretKey": creds.SecretKey})
}

func (s *Server) updateAccessKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled      *bool      `json:"enabled"`
		Name         *string    `json:"name"`
		Description  *string    `json:"description"`
		Expiration   *time.Time `json:"expiration"`
		NoExpiration bool       `json:"noExpiration"`
		Policy       *string    `json:"policy"`
		NewSecretKey string     `json:"newSecretKey"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !req.NoExpiration && !checkExpiry(w, req.Expiration) {
		return
	}
	upd := madmin.UpdateServiceAccountReq{NewSecretKey: req.NewSecretKey, NewExpiration: req.Expiration}
	if req.Enabled != nil {
		upd.NewStatus = "off"
		if *req.Enabled {
			upd.NewStatus = "on"
		}
	}
	if req.Name != nil {
		upd.NewName = *req.Name
	}
	if req.Description != nil {
		upd.NewDescription = *req.Description
	}
	if req.NoExpiration {
		zero := time.Unix(0, 0).UTC() // sentinel understood by MinIO as "no expiry"
		upd.NewExpiration = &zero
	}
	if req.Policy != nil {
		p := strings.TrimSpace(*req.Policy)
		if p == "" {
			// An empty statement list resets the key to inherit the parent's policy.
			upd.NewPolicy = json.RawMessage(`{"Version":"2012-10-17","Statement":[]}`)
		} else if pol, valid := validPolicyJSON(p); valid {
			upd.NewPolicy = pol
		} else {
			writeError(w, http.StatusBadRequest, "restricting policy is not valid JSON")
			return
		}
	}
	if err := conn(r).Admin.UpdateServiceAccount(r.Context(), r.PathValue("key"), upd); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) deleteAccessKey(w http.ResponseWriter, r *http.Request) {
	if err := conn(r).Admin.DeleteServiceAccount(r.Context(), r.PathValue("key")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}
