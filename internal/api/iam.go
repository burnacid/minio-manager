package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/minio/madmin-go/v3"

	"github.com/burnacid/minio-manager/internal/policy"
)

func splitPolicies(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func diff(current, desired []string) (add, remove []string) {
	for _, d := range desired {
		if !slices.Contains(current, d) {
			add = append(add, d)
		}
	}
	for _, c := range current {
		if !slices.Contains(desired, c) {
			remove = append(remove, c)
		}
	}
	return
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ---------- Dashboard ----------

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	se, ctx := conn(r), r.Context()
	type count struct {
		Value *int   `json:"value"`
		Error string `json:"error,omitempty"`
	}
	set := func(n int, err error) count {
		if err != nil {
			_, msg := classify(err)
			return count{Error: msg}
		}
		return count{Value: &n}
	}
	resp := map[string]any{}

	users, err := se.Admin.ListUsers(ctx)
	resp["users"] = set(len(users), err)
	groups, err := se.Admin.ListGroups(ctx)
	resp["groups"] = set(len(groups), err)
	pols, err := se.Admin.ListCannedPolicies(ctx)
	resp["policies"] = set(len(pols), err)

	acct, err := se.Admin.AccountInfo(ctx, madmin.AccountOpts{})
	if err == nil {
		var size, objects uint64
		for _, b := range acct.Buckets {
			size += b.Size
			objects += b.Objects
		}
		n := len(acct.Buckets)
		if bs, lerr := se.S3.ListBuckets(ctx); lerr == nil {
			n = len(bs) // live count; account info can lag after deletes
		}
		resp["buckets"] = set(n, nil)
		resp["usage"] = map[string]uint64{"size": size, "objects": objects}
	} else {
		resp["buckets"] = set(0, err)
	}

	if info, err := se.Admin.ServerInfo(ctx); err == nil {
		type srv struct {
			Endpoint string `json:"endpoint"`
			State    string `json:"state"`
			Version  string `json:"version"`
			Uptime   int64  `json:"uptime"`
			Drives   int    `json:"drives"`
			DrivesOK int    `json:"drivesOk"`
		}
		var servers []srv
		for _, p := range info.Servers {
			okDrives := 0
			for _, d := range p.Disks {
				if d.State == "ok" {
					okDrives++
				}
			}
			servers = append(servers, srv{p.Endpoint, p.State, p.Version, p.Uptime, len(p.Disks), okDrives})
		}
		resp["server"] = map[string]any{
			"mode":       info.Mode,
			"region":     info.Region,
			"deployment": info.DeploymentID,
			"usage":      info.Usage.Size,
			"servers":    servers,
		}
	} else {
		_, msg := classify(err)
		resp["serverError"] = msg
	}
	writeJSON(w, http.StatusOK, resp)
}

// ---------- Users ----------

type userDTO struct {
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Policies  []string `json:"policies"`
	Groups    []string `json:"groups"`
	UpdatedAt string   `json:"updatedAt,omitempty"`
}

func toUserDTO(name string, u madmin.UserInfo) userDTO {
	d := userDTO{Name: name, Status: string(u.Status), Policies: splitPolicies(u.PolicyName), Groups: orEmpty(u.MemberOf)}
	if !u.UpdatedAt.IsZero() {
		d.UpdatedAt = u.UpdatedAt.Format("2006-01-02T15:04:05Z07:00")
	}
	return d
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := conn(r).Admin.ListUsers(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]userDTO, 0, len(users))
	for name, u := range users {
		out = append(out, toUserDTO(name, u))
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	u, err := conn(r).Admin.GetUserInfo(r.Context(), name)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserDTO(name, u))
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccessKey string   `json:"accessKey"`
		SecretKey string   `json:"secretKey"`
		Policies  []string `json:"policies"`
		Groups    []string `json:"groups"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.AccessKey = strings.TrimSpace(req.AccessKey)
	if len(req.AccessKey) < 3 {
		writeError(w, http.StatusBadRequest, "access key must be at least 3 characters")
		return
	}
	if len(req.SecretKey) < 8 {
		writeError(w, http.StatusBadRequest, "secret key must be at least 8 characters")
		return
	}
	adm, ctx := conn(r).Admin, r.Context()
	if _, err := adm.GetUserInfo(ctx, req.AccessKey); err == nil {
		writeError(w, http.StatusConflict, "a user with this access key already exists")
		return
	}
	if err := adm.AddUser(ctx, req.AccessKey, req.SecretKey); err != nil {
		fail(w, err)
		return
	}
	if len(req.Policies) > 0 {
		if _, err := adm.AttachPolicy(ctx, madmin.PolicyAssociationReq{User: req.AccessKey, Policies: req.Policies}); err != nil {
			fail(w, err)
			return
		}
	}
	for _, g := range req.Groups {
		if err := adm.UpdateGroupMembers(ctx, madmin.GroupAddRemove{Group: g, Members: []string{req.AccessKey}}); err != nil {
			fail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]string{"name": req.AccessKey})
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	if err := conn(r).Admin.RemoveUser(r.Context(), r.PathValue("name")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) setUserStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	st := madmin.AccountDisabled
	if req.Enabled {
		st = madmin.AccountEnabled
	}
	if err := conn(r).Admin.SetUserStatus(r.Context(), r.PathValue("name"), st); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) setUserSecret(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SecretKey string `json:"secretKey"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.SecretKey) < 8 {
		writeError(w, http.StatusBadRequest, "secret key must be at least 8 characters")
		return
	}
	adm, ctx, name := conn(r).Admin, r.Context(), r.PathValue("name")
	u, err := adm.GetUserInfo(ctx, name)
	if err != nil {
		fail(w, err)
		return
	}
	// AddUser on an existing user updates the secret; restore the status afterwards
	// because MinIO re-enables the account when the secret is set.
	if err := adm.AddUser(ctx, name, req.SecretKey); err != nil {
		fail(w, err)
		return
	}
	if u.Status == madmin.AccountDisabled {
		if err := adm.SetUserStatus(ctx, name, madmin.AccountDisabled); err != nil {
			fail(w, err)
			return
		}
	}
	ok(w)
}

func (s *Server) setUserPolicies(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Policies []string `json:"policies"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	adm, ctx, name := conn(r).Admin, r.Context(), r.PathValue("name")
	u, err := adm.GetUserInfo(ctx, name)
	if err != nil {
		fail(w, err)
		return
	}
	add, remove := diff(splitPolicies(u.PolicyName), req.Policies)
	if len(add) > 0 {
		if _, err := adm.AttachPolicy(ctx, madmin.PolicyAssociationReq{User: name, Policies: add}); err != nil {
			fail(w, err)
			return
		}
	}
	if len(remove) > 0 {
		if _, err := adm.DetachPolicy(ctx, madmin.PolicyAssociationReq{User: name, Policies: remove}); err != nil {
			fail(w, err)
			return
		}
	}
	ok(w)
}

func (s *Server) setUserGroups(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Groups []string `json:"groups"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	adm, ctx, name := conn(r).Admin, r.Context(), r.PathValue("name")
	u, err := adm.GetUserInfo(ctx, name)
	if err != nil {
		fail(w, err)
		return
	}
	add, remove := diff(u.MemberOf, req.Groups)
	for _, g := range add {
		if err := adm.UpdateGroupMembers(ctx, madmin.GroupAddRemove{Group: g, Members: []string{name}}); err != nil {
			fail(w, err)
			return
		}
	}
	for _, g := range remove {
		if err := adm.UpdateGroupMembers(ctx, madmin.GroupAddRemove{Group: g, Members: []string{name}, IsRemove: true}); err != nil {
			fail(w, err)
			return
		}
	}
	ok(w)
}

// ---------- Groups ----------

type groupDTO struct {
	Name     string   `json:"name"`
	Status   string   `json:"status"`
	Members  []string `json:"members"`
	Policies []string `json:"policies"`
}

func (s *Server) listGroups(w http.ResponseWriter, r *http.Request) {
	adm, ctx := conn(r).Admin, r.Context()
	names, err := adm.ListGroups(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]groupDTO, 0, len(names))
	for _, n := range names {
		d, err := adm.GetGroupDescription(ctx, n)
		if err != nil {
			out = append(out, groupDTO{Name: n, Status: "unknown", Members: []string{}, Policies: []string{}})
			continue
		}
		out = append(out, groupDTO{Name: n, Status: d.Status, Members: orEmpty(d.Members), Policies: splitPolicies(d.Policy)})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getGroup(w http.ResponseWriter, r *http.Request) {
	d, err := conn(r).Admin.GetGroupDescription(r.Context(), r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, groupDTO{Name: d.Name, Status: d.Status, Members: orEmpty(d.Members), Policies: splitPolicies(d.Policy)})
}

func (s *Server) createGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string   `json:"name"`
		Members  []string `json:"members"`
		Policies []string `json:"policies"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "group name is required")
		return
	}
	adm, ctx := conn(r).Admin, r.Context()
	if _, err := adm.GetGroupDescription(ctx, req.Name); err == nil {
		writeError(w, http.StatusConflict, "a group with this name already exists")
		return
	}
	if err := adm.UpdateGroupMembers(ctx, madmin.GroupAddRemove{Group: req.Name, Members: orEmpty(req.Members), Status: madmin.GroupEnabled}); err != nil {
		fail(w, err)
		return
	}
	if len(req.Policies) > 0 {
		if _, err := adm.AttachPolicy(ctx, madmin.PolicyAssociationReq{Group: req.Name, Policies: req.Policies}); err != nil {
			fail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]string{"name": req.Name})
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	adm, ctx, name := conn(r).Admin, r.Context(), r.PathValue("name")
	d, err := adm.GetGroupDescription(ctx, name)
	if err != nil {
		fail(w, err)
		return
	}
	// A group can only be removed once it is empty.
	if len(d.Members) > 0 {
		if err := adm.UpdateGroupMembers(ctx, madmin.GroupAddRemove{Group: name, Members: d.Members, IsRemove: true}); err != nil {
			fail(w, err)
			return
		}
	}
	if err := adm.UpdateGroupMembers(ctx, madmin.GroupAddRemove{Group: name, Members: []string{}, IsRemove: true}); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) setGroupStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	st := madmin.GroupDisabled
	if req.Enabled {
		st = madmin.GroupEnabled
	}
	if err := conn(r).Admin.SetGroupStatus(r.Context(), r.PathValue("name"), st); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) setGroupMembers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Members []string `json:"members"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	adm, ctx, name := conn(r).Admin, r.Context(), r.PathValue("name")
	d, err := adm.GetGroupDescription(ctx, name)
	if err != nil {
		fail(w, err)
		return
	}
	add, remove := diff(d.Members, req.Members)
	if len(add) > 0 {
		if err := adm.UpdateGroupMembers(ctx, madmin.GroupAddRemove{Group: name, Members: add}); err != nil {
			fail(w, err)
			return
		}
	}
	if len(remove) > 0 {
		if err := adm.UpdateGroupMembers(ctx, madmin.GroupAddRemove{Group: name, Members: remove, IsRemove: true}); err != nil {
			fail(w, err)
			return
		}
	}
	ok(w)
}

func (s *Server) setGroupPolicies(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Policies []string `json:"policies"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	adm, ctx, name := conn(r).Admin, r.Context(), r.PathValue("name")
	d, err := adm.GetGroupDescription(ctx, name)
	if err != nil {
		fail(w, err)
		return
	}
	add, remove := diff(splitPolicies(d.Policy), req.Policies)
	if len(add) > 0 {
		if _, err := adm.AttachPolicy(ctx, madmin.PolicyAssociationReq{Group: name, Policies: add}); err != nil {
			fail(w, err)
			return
		}
	}
	if len(remove) > 0 {
		if _, err := adm.DetachPolicy(ctx, madmin.PolicyAssociationReq{Group: name, Policies: remove}); err != nil {
			fail(w, err)
			return
		}
	}
	ok(w)
}

// ---------- Policies ----------

var builtinPolicies = map[string]bool{
	"consoleAdmin": true, "readonly": true, "readwrite": true, "writeonly": true, "diagnostics": true,
}

type policyDTO struct {
	Name    string          `json:"name"`
	Builtin bool            `json:"builtin"`
	Users   []string        `json:"users"`
	Groups  []string        `json:"groups"`
	Policy  json.RawMessage `json:"policy,omitempty"`
}

func (s *Server) listPolicies(w http.ResponseWriter, r *http.Request) {
	adm, ctx := conn(r).Admin, r.Context()
	pols, err := adm.ListCannedPolicies(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	users := map[string][]string{}
	groups := map[string][]string{}
	if ents, err := adm.GetPolicyEntities(ctx, madmin.PolicyEntitiesQuery{}); err == nil {
		for _, pm := range ents.PolicyMappings {
			users[pm.Policy] = pm.Users
			groups[pm.Policy] = pm.Groups
		}
	}
	out := make([]policyDTO, 0, len(pols))
	for name := range pols {
		out = append(out, policyDTO{Name: name, Builtin: builtinPolicies[name], Users: orEmpty(users[name]), Groups: orEmpty(groups[name])})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getPolicy(w http.ResponseWriter, r *http.Request) {
	adm, ctx, name := conn(r).Admin, r.Context(), r.PathValue("name")
	info, err := adm.InfoCannedPolicyV2(ctx, name)
	if err != nil {
		fail(w, err)
		return
	}
	d := policyDTO{Name: name, Builtin: builtinPolicies[name], Policy: info.Policy, Users: []string{}, Groups: []string{}}
	if ents, err := adm.GetPolicyEntities(ctx, madmin.PolicyEntitiesQuery{Policy: []string{name}}); err == nil {
		for _, pm := range ents.PolicyMappings {
			if pm.Policy == name {
				d.Users, d.Groups = orEmpty(pm.Users), orEmpty(pm.Groups)
			}
		}
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) putPolicy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Policy json.RawMessage `json:"policy"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	name := r.PathValue("name")
	var doc policy.Document
	if err := json.Unmarshal(req.Policy, &doc); err != nil || len(doc.Statement) == 0 {
		writeError(w, http.StatusBadRequest, "policy must be a JSON document with at least one Statement")
		return
	}
	if err := conn(r).Admin.AddCannedPolicy(r.Context(), name, req.Policy); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) deletePolicy(w http.ResponseWriter, r *http.Request) {
	if err := conn(r).Admin.RemoveCannedPolicy(r.Context(), r.PathValue("name")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) buildPolicy(w http.ResponseWriter, r *http.Request) {
	var req policy.BuildRequest
	if !readJSON(w, r, &req) {
		return
	}
	doc, err := policy.Build(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, doc)
}
