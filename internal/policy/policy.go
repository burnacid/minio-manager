// Package policy builds IAM and bucket policy documents.
package policy

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Document is an S3/IAM policy document.
type Document struct {
	Version   string      `json:"Version"`
	Statement []Statement `json:"Statement"`
}

// Statement is one policy statement.
type Statement struct {
	Sid       string          `json:"Sid,omitempty"`
	Effect    string          `json:"Effect"`
	Principal json.RawMessage `json:"Principal,omitempty"`
	Action    StringOrSlice   `json:"Action"`
	Resource  StringOrSlice   `json:"Resource"`
}

// StringOrSlice decodes either a JSON string or an array of strings.
type StringOrSlice []string

func (s *StringOrSlice) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*s = []string{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*s = many
	return nil
}

const version = "2012-10-17"

// Access levels for the IAM policy builder.
const (
	AccessRead      = "read"
	AccessWrite     = "write"
	AccessReadWrite = "readwrite"
	AccessList      = "list"
	AccessFull      = "full" // s3:* incl. creating/deleting the bucket itself
)

var (
	bucketReadActions  = []string{"s3:GetBucketLocation", "s3:ListBucket"}
	objectReadActions  = []string{"s3:GetObject"}
	bucketWriteActions = []string{"s3:GetBucketLocation", "s3:ListBucketMultipartUploads"}
	objectWriteActions = []string{"s3:PutObject", "s3:DeleteObject", "s3:AbortMultipartUpload", "s3:ListMultipartUploadParts"}
)

// Rule grants one access level on a set of buckets (optionally limited to a prefix).
// Bucket names may contain wildcards and policy variables, e.g. "${aws:username}-*".
type Rule struct {
	Buckets      []string `json:"buckets"`
	Prefix       string   `json:"prefix"`
	Access       string   `json:"access"`
	CreateBucket bool     `json:"createBucket"` // also allow creating buckets matching Buckets
	DeleteBucket bool     `json:"deleteBucket"` // also allow deleting them (incl. MinIO force delete)
}

// BuildRequest is the input for Build.
type BuildRequest struct {
	Rules          []Rule `json:"rules"`
	ListAllBuckets bool   `json:"listAllBuckets"`
}

// Build turns simple rules into an IAM policy document.
func Build(req BuildRequest) (Document, error) {
	doc := Document{Version: version}
	if req.ListAllBuckets {
		doc.Statement = append(doc.Statement, Statement{
			Effect:   "Allow",
			Action:   []string{"s3:ListAllMyBuckets"},
			Resource: []string{"arn:aws:s3:::*"},
		})
	}
	if len(req.Rules) == 0 && !req.ListAllBuckets {
		return doc, fmt.Errorf("add at least one rule")
	}
	for i, r := range req.Rules {
		if len(r.Buckets) == 0 {
			return doc, fmt.Errorf("rule %d: choose at least one bucket", i+1)
		}
		prefix := strings.TrimLeft(r.Prefix, "/")
		var bucketActs, objectActs []string
		switch r.Access {
		case AccessRead:
			bucketActs, objectActs = bucketReadActions, objectReadActions
		case AccessWrite:
			bucketActs, objectActs = bucketWriteActions, objectWriteActions
		case AccessReadWrite:
			bucketActs = union(bucketReadActions, bucketWriteActions)
			objectActs = union(objectReadActions, objectWriteActions)
		case AccessList:
			bucketActs = bucketReadActions
		case AccessFull:
			bucketActs, objectActs = []string{"s3:*"}, []string{"s3:*"}
		default:
			return doc, fmt.Errorf("rule %d: unknown access %q", i+1, r.Access)
		}
		if r.CreateBucket && r.Access != AccessFull {
			bucketActs = union(bucketActs, []string{"s3:CreateBucket"})
		}
		if r.DeleteBucket && r.Access != AccessFull {
			bucketActs = union(bucketActs, []string{"s3:DeleteBucket", "s3:ForceDeleteBucket"})
		}
		var bucketRes, objectRes []string
		for _, b := range r.Buckets {
			b = strings.TrimSpace(b)
			if b == "" {
				return doc, fmt.Errorf("rule %d: empty bucket name", i+1)
			}
			bucketRes = append(bucketRes, "arn:aws:s3:::"+b)
			objectRes = append(objectRes, "arn:aws:s3:::"+b+"/"+prefix+"*")
		}
		doc.Statement = append(doc.Statement, Statement{Effect: "Allow", Action: bucketActs, Resource: bucketRes})
		if len(objectActs) > 0 {
			doc.Statement = append(doc.Statement, Statement{Effect: "Allow", Action: objectActs, Resource: objectRes})
		}
	}
	return doc, nil
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string{}, a...), b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// Anonymous (bucket policy) presets, matching `mc anonymous set`.
const (
	AnonPrivate  = "private"
	AnonDownload = "download"
	AnonUpload   = "upload"
	AnonPublic   = "public"
	AnonCustom   = "custom"
)

var anyPrincipal = json.RawMessage(`{"AWS":["*"]}`)

// AnonymousPolicy returns the bucket policy JSON for a preset ("" for private).
func AnonymousPolicy(bucket, preset string) (string, error) {
	var read, write bool
	switch preset {
	case AnonPrivate:
		return "", nil
	case AnonDownload:
		read = true
	case AnonUpload:
		write = true
	case AnonPublic:
		read, write = true, true
	default:
		return "", fmt.Errorf("unknown preset %q", preset)
	}
	var bActs, oActs []string
	if read {
		bActs = append(bActs, "s3:GetBucketLocation", "s3:ListBucket")
		oActs = append(oActs, "s3:GetObject")
	}
	if write {
		bActs = union(bActs, []string{"s3:GetBucketLocation", "s3:ListBucketMultipartUploads"})
		oActs = append(oActs, objectWriteActions...)
	}
	doc := Document{Version: version, Statement: []Statement{
		{Effect: "Allow", Principal: anyPrincipal, Action: bActs, Resource: []string{"arn:aws:s3:::" + bucket}},
		{Effect: "Allow", Principal: anyPrincipal, Action: oActs, Resource: []string{"arn:aws:s3:::" + bucket + "/*"}},
	}}
	b, err := json.Marshal(doc)
	return string(b), err
}

// ClassifyAnonymous detects which preset an existing bucket policy corresponds to.
func ClassifyAnonymous(bucket, policyJSON string) string {
	if strings.TrimSpace(policyJSON) == "" {
		return AnonPrivate
	}
	var doc Document
	if err := json.Unmarshal([]byte(policyJSON), &doc); err != nil {
		return AnonCustom
	}
	acts := map[string]bool{}
	for _, st := range doc.Statement {
		if st.Effect != "Allow" || !isAnonymous(st.Principal) {
			return AnonCustom
		}
		for _, res := range st.Resource {
			if res != "arn:aws:s3:::"+bucket && res != "arn:aws:s3:::"+bucket+"/*" {
				return AnonCustom
			}
		}
		for _, a := range st.Action {
			acts[a] = true
		}
	}
	if len(acts) == 0 {
		return AnonPrivate
	}
	for _, preset := range []string{AnonPublic, AnonDownload, AnonUpload} {
		p, _ := AnonymousPolicy(bucket, preset)
		var pd Document
		_ = json.Unmarshal([]byte(p), &pd)
		want := map[string]bool{}
		for _, st := range pd.Statement {
			for _, a := range st.Action {
				want[a] = true
			}
		}
		if sameKeys(acts, want) {
			return preset
		}
	}
	return AnonCustom
}

func isAnonymous(p json.RawMessage) bool {
	var s string
	if json.Unmarshal(p, &s) == nil {
		return s == "*"
	}
	var m map[string]StringOrSlice
	if json.Unmarshal(p, &m) != nil {
		return false
	}
	aws := m["AWS"]
	return len(m) == 1 && len(aws) == 1 && aws[0] == "*"
}

func sameKeys(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	ka := make([]string, 0, len(a))
	for k := range a {
		ka = append(ka, k)
	}
	sort.Strings(ka)
	for _, k := range ka {
		if !b[k] {
			return false
		}
	}
	return true
}
