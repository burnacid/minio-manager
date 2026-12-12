package policy

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestBuildReadWithPrefix(t *testing.T) {
	doc, err := Build(BuildRequest{Rules: []Rule{{Buckets: []string{"data", "logs"}, Prefix: "/team/", Access: AccessRead}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Statement) != 2 {
		t.Fatalf("want 2 statements, got %d", len(doc.Statement))
	}
	if !slices.Equal(doc.Statement[0].Resource, []string{"arn:aws:s3:::data", "arn:aws:s3:::logs"}) {
		t.Fatalf("bucket resources: %v", doc.Statement[0].Resource)
	}
	if !slices.Equal(doc.Statement[1].Resource, []string{"arn:aws:s3:::data/team/*", "arn:aws:s3:::logs/team/*"}) {
		t.Fatalf("object resources: %v", doc.Statement[1].Resource)
	}
	if !slices.Equal(doc.Statement[1].Action, []string{"s3:GetObject"}) {
		t.Fatalf("object actions: %v", doc.Statement[1].Action)
	}
}

func TestBuildReadWriteAndListAll(t *testing.T) {
	doc, err := Build(BuildRequest{ListAllBuckets: true, Rules: []Rule{{Buckets: []string{"b"}, Access: AccessReadWrite}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Statement) != 3 || doc.Statement[0].Action[0] != "s3:ListAllMyBuckets" {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	acts := doc.Statement[2].Action
	for _, a := range []string{"s3:GetObject", "s3:PutObject", "s3:DeleteObject"} {
		if !slices.Contains(acts, a) {
			t.Fatalf("missing %s in %v", a, acts)
		}
	}
	// No duplicates in merged bucket actions.
	b := doc.Statement[1].Action
	if len(b) != 3 {
		t.Fatalf("expected 3 unique bucket actions, got %v", b)
	}
}

func TestBuildListOnlyHasNoObjectStatement(t *testing.T) {
	doc, err := Build(BuildRequest{Rules: []Rule{{Buckets: []string{"b"}, Access: AccessList}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Statement) != 1 {
		t.Fatalf("want 1 statement, got %d", len(doc.Statement))
	}
}

func TestBuildErrors(t *testing.T) {
	cases := []BuildRequest{
		{},
		{Rules: []Rule{{Access: AccessRead}}},
		{Rules: []Rule{{Buckets: []string{"b"}, Access: "admin"}}},
		{Rules: []Rule{{Buckets: []string{" "}, Access: AccessRead}}},
	}
	for i, c := range cases {
		if _, err := Build(c); err == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
}

func TestAnonymousRoundTrip(t *testing.T) {
	for _, p := range []string{AnonDownload, AnonUpload, AnonPublic} {
		js, err := AnonymousPolicy("pics", p)
		if err != nil {
			t.Fatal(err)
		}
		if !json.Valid([]byte(js)) {
			t.Fatal("invalid json")
		}
		if got := ClassifyAnonymous("pics", js); got != p {
			t.Errorf("preset %s classified as %s", p, got)
		}
	}
	if js, _ := AnonymousPolicy("pics", AnonPrivate); js != "" {
		t.Error("private should be empty")
	}
	if ClassifyAnonymous("pics", "") != AnonPrivate {
		t.Error("empty policy should be private")
	}
}

func TestClassifyMcStylePolicy(t *testing.T) {
	// Shape produced by `mc anonymous set download`.
	js := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":["s3:GetBucketLocation","s3:ListBucket"],"Resource":["arn:aws:s3:::pics"]},{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":["s3:GetObject"],"Resource":["arn:aws:s3:::pics/*"]}]}`
	if got := ClassifyAnonymous("pics", js); got != AnonDownload {
		t.Fatalf("got %s", got)
	}
	custom := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"arn:aws:s3:::pics/public/*"}]}`
	if got := ClassifyAnonymous("pics", custom); got != AnonCustom {
		t.Fatalf("got %s", got)
	}
}

func TestBuildPerUserBuckets(t *testing.T) {
	doc, err := Build(BuildRequest{ListAllBuckets: true, Rules: []Rule{{Buckets: []string{"${aws:username}-*"}, Access: AccessFull}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Statement) != 3 {
		t.Fatalf("want 3 statements, got %d", len(doc.Statement))
	}
	if !slices.Equal(doc.Statement[1].Resource, []string{"arn:aws:s3:::${aws:username}-*"}) || !slices.Equal(doc.Statement[1].Action, []string{"s3:*"}) {
		t.Fatalf("bucket statement: %+v", doc.Statement[1])
	}
	if !slices.Equal(doc.Statement[2].Resource, []string{"arn:aws:s3:::${aws:username}-*/*"}) {
		t.Fatalf("object statement: %+v", doc.Statement[2])
	}
}

func TestBuildCreateBucket(t *testing.T) {
	doc, err := Build(BuildRequest{Rules: []Rule{{Buckets: []string{"${aws:username}-*"}, Access: AccessReadWrite, CreateBucket: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(doc.Statement[0].Action, "s3:CreateBucket") {
		t.Fatalf("missing s3:CreateBucket: %v", doc.Statement[0].Action)
	}
	if slices.Contains(doc.Statement[0].Action, "s3:DeleteBucket") || slices.Contains(doc.Statement[0].Action, "s3:*") {
		t.Fatalf("must not grant bucket deletion: %v", doc.Statement[0].Action)
	}
	// Without the flag, no CreateBucket.
	doc, _ = Build(BuildRequest{Rules: []Rule{{Buckets: []string{"b"}, Access: AccessReadWrite}}})
	if slices.Contains(doc.Statement[0].Action, "s3:CreateBucket") {
		t.Fatal("CreateBucket granted without flag")
	}
}

func TestBuildDeleteBucket(t *testing.T) {
	doc, err := Build(BuildRequest{Rules: []Rule{{Buckets: []string{"${aws:username}-*"}, Access: AccessReadWrite, CreateBucket: true, DeleteBucket: true}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"s3:CreateBucket", "s3:DeleteBucket", "s3:ForceDeleteBucket"} {
		if !slices.Contains(doc.Statement[0].Action, a) {
			t.Fatalf("missing %s: %v", a, doc.Statement[0].Action)
		}
	}
	if slices.Contains(doc.Statement[0].Action, "s3:PutBucketPolicy") {
		t.Fatal("must not allow changing the bucket policy")
	}
}
