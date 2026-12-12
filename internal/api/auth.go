package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/minio/madmin-go/v3"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/burnacid/minio-manager/internal/policy"
	"github.com/burnacid/minio-manager/internal/session"
	"github.com/burnacid/minio-manager/internal/vault"
)

// endpoint is a parsed MinIO server address.
type endpoint struct {
	Host    string // host[:port] as the SDKs expect it
	Secure  bool
	Display string // normalised URL
}

// parseEndpoint accepts a URL such as https://s3.example.com or http://10.0.0.5:9000.
func parseEndpoint(raw string) (endpoint, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		return endpoint{}, errors.New("endpoint must start with http:// or https://")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return endpoint{}, errors.New("endpoint must be a URL like https://s3.example.com or http://10.0.0.5:9000")
	}
	if u.Path != "" && u.Path != "/" {
		return endpoint{}, errors.New("endpoint must not contain a path; MinIO needs to be served at the root of its host")
	}
	return endpoint{Host: u.Host, Secure: u.Scheme == "https", Display: u.Scheme + "://" + u.Host}, nil
}

// dial builds MinIO clients for a server address and credentials. No request is made.
func (s *Server) dial(rawEndpoint string, skipVerify bool, accessKey, secretKey string) (*session.Conn, error) {
	ep, err := parseEndpoint(rawEndpoint)
	if err != nil {
		return nil, err
	}
	tr := s.secureTr
	if skipVerify {
		tr = s.skipTr
	}
	creds := credentials.NewStaticV4(accessKey, secretKey, "")
	adm, err := madmin.NewWithOptions(ep.Host, &madmin.Options{Creds: creds, Secure: ep.Secure, Transport: tr})
	if err != nil {
		return nil, err
	}
	s3, err := minio.New(ep.Host, &minio.Options{Creds: creds, Secure: ep.Secure, Transport: tr})
	if err != nil {
		return nil, err
	}
	return &session.Conn{AccessKey: accessKey, Endpoint: ep.Display, Admin: adm, S3: s3}, nil
}

func secretAAD(userID, serverID string) []byte { return []byte(userID + "|" + serverID) }

// connFor returns the (cached) connection to one of the user's servers.
// On failure it returns nil with an HTTP status and message.
func (s *Server) connFor(u *reqUser, serverID string) (*session.Conn, int, string) {
	if c := u.sess.Conn(serverID); c != nil {
		return c, 0, ""
	}
	sv, err := s.db.Server(u.user.ID, serverID)
	if err != nil {
		return nil, http.StatusNotFound, "server not found"
	}
	if len(sv.SecretEnc) == 0 {
		return nil, http.StatusConflict, "The credentials for this server must be entered again (the password was reset). Edit the server on the Servers page."
	}
	dek := u.sess.DEK()
	defer vault.Zero(dek)
	secret, err := vault.Open(dek, sv.SecretEnc, secretAAD(u.user.ID, sv.ID))
	if err != nil {
		return nil, http.StatusConflict, "The stored credentials for this server cannot be decrypted. Edit the server and enter them again."
	}
	c, err := s.dial(sv.Endpoint, sv.SkipVerify, sv.AccessKey, string(secret))
	vault.Zero(secret)
	if err != nil {
		return nil, http.StatusBadRequest, err.Error()
	}
	c.ServerID = sv.ID
	u.sess.SetConn(c)
	return c, 0, ""
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.meInfo(r.Context(), conn(r)))
}

type permissions struct {
	Users      bool `json:"users"`
	Groups     bool `json:"groups"`
	Policies   bool `json:"policies"`
	AccessKeys bool `json:"accessKeys"`
	Buckets    bool `json:"buckets"`
	ServerInfo bool `json:"serverInfo"`
}

type meResponse struct {
	AccessKey   string      `json:"accessKey"`
	Endpoint    string      `json:"endpoint"`
	IsAdmin     bool        `json:"isAdmin"`
	Permissions permissions `json:"permissions"`
	// CreateBucket tells the UI which bucket names this identity may create.
	CreateBucket policy.CreateScope `json:"createBucket"`
}

// meInfo probes, in parallel and read-only, which areas the identity may use,
// so the UI can hide what is not accessible.
func (s *Server) meInfo(ctx context.Context, c *session.Conn) meResponse {
	accessKey, adm, s3 := c.AccessKey, c.Admin, c.S3
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var p permissions
	var wg sync.WaitGroup
	probe := func(dst *bool, fn func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			*dst = fn() == nil
		}()
	}
	probe(&p.Users, func() error { _, err := adm.ListUsers(ctx); return err })
	probe(&p.Groups, func() error { _, err := adm.ListGroups(ctx); return err })
	probe(&p.Policies, func() error { _, err := adm.ListCannedPolicies(ctx); return err })
	probe(&p.AccessKeys, func() error { _, err := adm.ListServiceAccounts(ctx, ""); return err })
	probe(&p.ServerInfo, func() error { _, err := adm.ServerInfo(ctx); return err })
	var listErr, acctErr, svcErr error
	var acct madmin.AccountInfo
	var svc madmin.InfoServiceAccountResp
	probe(new(bool), func() error { _, listErr = s3.ListBuckets(ctx); return listErr })
	probe(new(bool), func() error { acct, acctErr = adm.AccountInfo(ctx, madmin.AccountOpts{}); return acctErr })
	// For an access key, ${aws:username} resolves to the parent user.
	probe(new(bool), func() error { svc, svcErr = adm.InfoServiceAccount(ctx, accessKey); return svcErr })
	wg.Wait()
	p.Buckets = listErr == nil || acctErr == nil

	scope := policy.CreateScope{Unrestricted: true, Patterns: []string{}}
	if acctErr == nil {
		username := accessKey
		if svcErr == nil && svc.ParentUser != "" {
			username = svc.ParentUser
		}
		scope = policy.CreateBucketScope(acct.Policy, username)
	}

	return meResponse{AccessKey: accessKey, Endpoint: c.Endpoint, IsAdmin: p.Users && p.Policies, Permissions: p, CreateBucket: scope}
}
