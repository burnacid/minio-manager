package policy

import (
	"slices"
	"testing"
)

func TestCreateBucketScope(t *testing.T) {
	perUser := `{"Version":"2012-10-17","Statement":[
	 {"Effect":"Allow","Action":["s3:CreateBucket","s3:ListBucket"],"Resource":["arn:aws:s3:::${aws:username}-*"]},
	 {"Effect":"Allow","Action":["s3:PutObject"],"Resource":["arn:aws:s3:::${aws:username}-*/*"]}]}`
	sc := CreateBucketScope([]byte(perUser), "bob")
	if sc.Unrestricted || !slices.Equal(sc.Patterns, []string{"bob-*"}) {
		t.Fatalf("per-user: %+v", sc)
	}

	admin := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:*"],"Resource":["arn:aws:s3:::*"]}]}`
	if sc := CreateBucketScope([]byte(admin), "x"); !sc.Unrestricted {
		t.Fatalf("admin: %+v", sc)
	}

	readOnly := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:GetObject","s3:ListBucket"],"Resource":["arn:aws:s3:::*"]}]}`
	if sc := CreateBucketScope([]byte(readOnly), "x"); sc.Unrestricted || len(sc.Patterns) != 0 {
		t.Fatalf("read-only: %+v", sc)
	}

	// String-valued Action/Resource, wildcard action, multiple statements.
	mixed := `{"Version":"2012-10-17","Statement":[
	 {"Effect":"Allow","Action":"s3:Create*","Resource":"arn:aws:s3:::team-a"},
	 {"Effect":"Allow","Action":"s3:*","Resource":["arn:aws:s3:::${aws:username}","arn:aws:s3:::${aws:username}/*"]},
	 {"Effect":"Deny","Action":"s3:CreateBucket","Resource":"arn:aws:s3:::x-*"}]}`
	sc = CreateBucketScope([]byte(mixed), "carol")
	if sc.Unrestricted || !slices.Equal(sc.Patterns, []string{"team-a", "carol"}) {
		t.Fatalf("mixed: %+v", sc)
	}

	if sc := CreateBucketScope(nil, "x"); !sc.Unrestricted {
		t.Fatal("unknown policy must not restrict the UI")
	}
}
