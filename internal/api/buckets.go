package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/minio/madmin-go/v3"
	"github.com/minio/minio-go/v7"

	"github.com/burnacid/minio-manager/internal/policy"
)

type bucketDTO struct {
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	Size    *uint64   `json:"size,omitempty"`
	Objects *uint64   `json:"objects,omitempty"`
	Read    *bool     `json:"read,omitempty"`
	Write   *bool     `json:"write,omitempty"`
}

// listBuckets uses the live S3 listing as the source of truth (it honours policy
// variables such as ${aws:username}, which account info does not) and adds
// size/object counts and access flags from account info where available.
func (s *Server) listBuckets(w http.ResponseWriter, r *http.Request) {
	se, ctx := conn(r), r.Context()
	acct, acctErr := se.Admin.AccountInfo(ctx, madmin.AccountOpts{})
	info := map[string]madmin.BucketAccessInfo{}
	if acctErr == nil {
		for _, b := range acct.Buckets {
			info[b.Name] = b
		}
	}
	out := []bucketDTO{}
	bs, listErr := se.S3.ListBuckets(ctx)
	switch {
	case listErr == nil:
		for _, b := range bs {
			d := bucketDTO{Name: b.Name, Created: b.CreationDate}
			if a, ok := info[b.Name]; ok {
				size, objs, rd, wr := a.Size, a.Objects, a.Access.Read, a.Access.Write
				d.Size, d.Objects, d.Read, d.Write = &size, &objs, &rd, &wr
			}
			out = append(out, d)
		}
	case acctErr == nil:
		for _, a := range acct.Buckets {
			size, objs, rd, wr := a.Size, a.Objects, a.Access.Read, a.Access.Write
			out = append(out, bucketDTO{Name: a.Name, Created: a.Created, Size: &size, Objects: &objs, Read: &rd, Write: &wr})
		}
	default:
		fail(w, listErr)
		return
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getBucket(w http.ResponseWriter, r *http.Request) {
	se, ctx, b := conn(r), r.Context(), r.PathValue("bucket")
	exists, err := se.S3.BucketExists(ctx, b)
	if err != nil {
		fail(w, err)
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "bucket not found")
		return
	}
	resp := map[string]any{"name": b}
	errs := map[string]string{}
	note := func(k string, err error) {
		_, msg := classify(err)
		errs[k] = msg
	}

	if v, err := se.S3.GetBucketVersioning(ctx, b); err == nil {
		resp["versioning"] = v.Status // "", "Enabled", "Suspended"
	} else {
		note("versioning", err)
	}
	if _, mode, _, _, err := se.S3.GetObjectLockConfig(ctx, b); err == nil {
		resp["objectLock"] = true
		if mode != nil {
			resp["objectLockMode"] = string(*mode)
		}
	} else {
		resp["objectLock"] = false
	}
	if q, err := se.Admin.GetBucketQuota(ctx, b); err == nil {
		size := q.Size
		if size == 0 {
			size = q.Quota
		}
		resp["quota"] = size
	} else {
		note("quota", err)
	}
	if pol, err := se.S3.GetBucketPolicy(ctx, b); err == nil {
		resp["anonymous"] = policy.ClassifyAnonymous(b, pol)
		resp["bucketPolicy"] = pol
	} else {
		note("anonymous", err)
	}
	resp["errors"] = errs
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) createBucket(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string `json:"name"`
		Region     string `json:"region"`
		Versioning bool   `json:"versioning"`
		ObjectLock bool   `json:"objectLock"`
		Quota      uint64 `json:"quota"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	se, ctx := conn(r), r.Context()
	existed := false
	if err := se.S3.MakeBucket(ctx, req.Name, minio.MakeBucketOptions{Region: req.Region, ObjectLocking: req.ObjectLock}); err != nil {
		switch minio.ToErrorResponse(err).Code {
		case "BucketAlreadyOwnedByYou":
			// Already created (e.g. by an earlier click): treat as success and
			// leave its existing settings untouched.
			writeJSON(w, http.StatusOK, map[string]any{"name": req.Name, "existed": true})
			return
		case "BucketAlreadyExists":
			writeError(w, http.StatusConflict, "a bucket with this name already exists; bucket names are shared by all users, choose another")
			return
		}
		fail(w, err)
		return
	}
	if req.Versioning && !req.ObjectLock { // object lock enables versioning itself
		if err := se.S3.EnableVersioning(ctx, req.Name); err != nil {
			fail(w, err)
			return
		}
	}
	if req.Quota > 0 {
		if err := se.Admin.SetBucketQuota(ctx, req.Name, &madmin.BucketQuota{Size: req.Quota, Type: madmin.HardQuota}); err != nil {
			fail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"name": req.Name, "existed": existed})
}

func (s *Server) deleteBucket(w http.ResponseWriter, r *http.Request) {
	se, ctx, b := conn(r), r.Context(), r.PathValue("bucket")
	force := r.URL.Query().Get("force") == "true"
	err := se.S3.RemoveBucketWithOptions(ctx, b, minio.RemoveBucketOptions{ForceDelete: force})
	if err != nil && force && minio.ToErrorResponse(err).Code == "MethodNotAllowed" {
		// MinIO refuses force-delete on object-locked buckets: remove every
		// version ourselves (bypassing governance retention), then the bucket.
		err = s.emptyBucket(ctx, se.S3, b)
		if err == nil {
			err = se.S3.RemoveBucket(ctx, b)
		}
		if err != nil {
			status, msg := classify(err)
			writeError(w, status, "could not empty the object-locked bucket (objects under retention or legal hold cannot be deleted): "+msg)
			return
		}
	}
	if err != nil {
		if minio.ToErrorResponse(err).Code == "BucketNotEmpty" {
			writeError(w, http.StatusConflict, "bucket is not empty; tick \"delete all objects\" to force removal")
			return
		}
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) setVersioning(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	se, ctx, b := conn(r), r.Context(), r.PathValue("bucket")
	var err error
	if req.Enabled {
		err = se.S3.EnableVersioning(ctx, b)
	} else {
		err = se.S3.SuspendVersioning(ctx, b)
	}
	if err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) setQuota(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Size uint64 `json:"size"` // bytes; 0 clears the quota
	}
	if !readJSON(w, r, &req) {
		return
	}
	q := &madmin.BucketQuota{}
	if req.Size > 0 {
		q = &madmin.BucketQuota{Size: req.Size, Type: madmin.HardQuota}
	}
	if err := conn(r).Admin.SetBucketQuota(r.Context(), r.PathValue("bucket"), q); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) setAnonymous(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Preset string `json:"preset"`
		Policy string `json:"policy"` // used when preset == custom
	}
	if !readJSON(w, r, &req) {
		return
	}
	b := r.PathValue("bucket")
	var pol string
	if req.Preset == policy.AnonCustom {
		p, valid := validPolicyJSON(req.Policy)
		if !valid {
			writeError(w, http.StatusBadRequest, "bucket policy is not valid JSON")
			return
		}
		pol = string(p)
	} else {
		var err error
		if pol, err = policy.AnonymousPolicy(b, req.Preset); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := conn(r).S3.SetBucketPolicy(r.Context(), b, pol); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// ---------- Objects ----------

type objectDTO struct {
	Key          string     `json:"key"`
	Name         string     `json:"name"`
	IsFolder     bool       `json:"isFolder"`
	Size         int64      `json:"size"`
	LastModified *time.Time `json:"lastModified,omitempty"`
	ContentType  string     `json:"contentType,omitempty"`
}

const maxListedObjects = 1000

func (s *Server) listObjects(w http.ResponseWriter, r *http.Request) {
	se, b := conn(r), r.PathValue("bucket")
	prefix := r.URL.Query().Get("prefix")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	out := []objectDTO{}
	truncated := false
	for obj := range se.S3.ListObjects(ctx, b, minio.ListObjectsOptions{Prefix: prefix, Recursive: false, StartAfter: r.URL.Query().Get("after")}) {
		if obj.Err != nil {
			fail(w, obj.Err)
			return
		}
		if len(out) >= maxListedObjects {
			truncated = true
			break
		}
		name := strings.TrimPrefix(obj.Key, prefix)
		if strings.HasSuffix(obj.Key, "/") {
			if obj.Key == prefix {
				continue // the folder marker of the current folder
			}
			out = append(out, objectDTO{Key: obj.Key, Name: name, IsFolder: true})
			continue
		}
		lm := obj.LastModified
		out = append(out, objectDTO{Key: obj.Key, Name: name, Size: obj.Size, LastModified: &lm, ContentType: obj.ContentType})
	}
	writeJSON(w, http.StatusOK, map[string]any{"objects": out, "truncated": truncated})
}

// uploadObjects streams multipart form files straight into MinIO.
// Each file part's filename may contain a relative path (folder uploads).
func (s *Server) uploadObjects(w http.ResponseWriter, r *http.Request) {
	se, b := conn(r), r.PathValue("bucket")
	prefix := r.URL.Query().Get("prefix")
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected multipart/form-data")
		return
	}
	uploaded := []string{}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if part.FormName() != "file" {
			part.Close()
			continue
		}
		rel, err := cleanRelPath(rawFilename(part))
		if err != nil {
			part.Close()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		key := prefix + rel
		ct := part.Header.Get("Content-Type")
		if ct == "" || ct == "application/octet-stream" {
			if guess := mime.TypeByExtension(path.Ext(rel)); guess != "" {
				ct = guess
			}
		}
		_, err = se.S3.PutObject(r.Context(), b, key, part, -1, minio.PutObjectOptions{ContentType: ct, PartSize: 16 << 20})
		part.Close()
		if err != nil {
			fail(w, err)
			return
		}
		uploaded = append(uploaded, key)
	}
	writeJSON(w, http.StatusOK, map[string]any{"uploaded": uploaded})
}

// rawFilename returns the filename from Content-Disposition without Go's
// base-name stripping, so relative folder paths survive.
func rawFilename(p *multipart.Part) string {
	if _, params, err := mime.ParseMediaType(p.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
		return params["filename"]
	}
	return p.FileName()
}

func cleanRelPath(name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	clean := path.Clean("/" + name)[1:]
	if clean == "" || clean == "." || strings.HasSuffix(name, "/") {
		return "", fmt.Errorf("invalid file name %q", name)
	}
	return clean, nil
}

func (s *Server) deleteObjects(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Keys []string `json:"keys"` // keys ending in "/" delete the whole folder
	}
	if !readJSON(w, r, &req) {
		return
	}
	se, ctx, b := conn(r), r.Context(), r.PathValue("bucket")
	objs := make(chan minio.ObjectInfo)
	go func() {
		defer close(objs)
		for _, k := range req.Keys {
			if strings.HasSuffix(k, "/") {
				for o := range se.S3.ListObjects(ctx, b, minio.ListObjectsOptions{Prefix: k, Recursive: true}) {
					if o.Err != nil {
						return
					}
					objs <- o
				}
				objs <- minio.ObjectInfo{Key: k} // folder marker, if any
			} else {
				objs <- minio.ObjectInfo{Key: k}
			}
		}
	}()
	var firstErr error
	for e := range se.S3.RemoveObjects(ctx, b, objs, minio.RemoveObjectsOptions{}) {
		if e.Err != nil && firstErr == nil && minio.ToErrorResponse(e.Err).Code != "NoSuchKey" {
			firstErr = e.Err
		}
	}
	if firstErr != nil {
		fail(w, firstErr)
		return
	}
	ok(w)
}

func (s *Server) createFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Prefix string `json:"prefix"`
		Name   string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	rel, err := cleanRelPath(strings.Trim(req.Name, "/"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid folder name")
		return
	}
	key := req.Prefix + rel + "/"
	if _, err := conn(r).S3.PutObject(r.Context(), r.PathValue("bucket"), key, strings.NewReader(""), 0, minio.PutObjectOptions{}); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) downloadObject(w http.ResponseWriter, r *http.Request) {
	se, ctx, b := conn(r), r.Context(), r.PathValue("bucket")
	key := r.URL.Query().Get("key")
	obj, err := se.S3.GetObject(ctx, b, key, minio.GetObjectOptions{})
	if err != nil {
		fail(w, err)
		return
	}
	defer obj.Close()
	st, err := obj.Stat()
	if err != nil {
		fail(w, err)
		return
	}
	ct := st.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", fmt.Sprint(st.Size))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(key)}))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, obj)
}

// emptyBucket deletes all object versions and delete markers in a bucket.
func (s *Server) emptyBucket(ctx context.Context, c *minio.Client, bucket string) error {
	objs := make(chan minio.ObjectInfo)
	listErr := make(chan error, 1)
	go func() {
		defer close(objs)
		for o := range c.ListObjects(ctx, bucket, minio.ListObjectsOptions{Recursive: true, WithVersions: true}) {
			if o.Err != nil {
				listErr <- o.Err
				return
			}
			objs <- o
		}
		listErr <- nil
	}()
	var firstErr error
	for e := range c.RemoveObjects(ctx, bucket, objs, minio.RemoveObjectsOptions{GovernanceBypass: true}) {
		if e.Err != nil && firstErr == nil {
			firstErr = e.Err
		}
	}
	if err := <-listErr; err != nil {
		return err
	}
	return firstErr
}
