package policy

import (
	"encoding/json"
	"path"
	"strings"
)

// CreateScope describes which bucket names an identity may create.
type CreateScope struct {
	// Unrestricted is true when any bucket name is allowed (or it can't be determined).
	Unrestricted bool `json:"unrestricted"`
	// Patterns lists allowed bucket name patterns (wildcards * and ?), with
	// ${aws:username} already substituted. Empty and !Unrestricted = no create right.
	Patterns []string `json:"patterns"`
}

// CreateBucketScope analyses an (effective) policy document for s3:CreateBucket.
// Deny statements and conditions are not evaluated; MinIO still enforces them.
func CreateBucketScope(policyJSON []byte, username string) CreateScope {
	var doc Document
	if len(policyJSON) == 0 || json.Unmarshal(policyJSON, &doc) != nil {
		return CreateScope{Unrestricted: true, Patterns: []string{}}
	}
	seen := map[string]bool{}
	patterns := []string{}
	for _, st := range doc.Statement {
		if st.Effect != "Allow" || !actionMatches(st.Action, "s3:CreateBucket") {
			continue
		}
		for _, res := range st.Resource {
			res = strings.ReplaceAll(res, "${aws:username}", username)
			if res == "*" {
				return CreateScope{Unrestricted: true, Patterns: []string{}}
			}
			b, ok := strings.CutPrefix(res, "arn:aws:s3:::")
			if !ok || b == "" {
				continue
			}
			if b == "*" {
				return CreateScope{Unrestricted: true, Patterns: []string{}}
			}
			if strings.Contains(b, "/") {
				continue // object resources don't grant bucket creation
			}
			if !seen[b] {
				seen[b] = true
				patterns = append(patterns, b)
			}
		}
	}
	return CreateScope{Patterns: patterns}
}

func actionMatches(actions []string, want string) bool {
	for _, a := range actions {
		if ok, _ := path.Match(strings.ToLower(a), strings.ToLower(want)); ok {
			return true
		}
	}
	return false
}
