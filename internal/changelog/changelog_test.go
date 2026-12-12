package changelog

import (
	"testing"

	minimanager "github.com/burnacid/minio-manager"
)

func TestParse(t *testing.T) {
	md := []byte(`# Changelog

intro text

## [Unreleased]

## [1.1.0] - 2027-01-02

### Added

- New thing
  that wraps.
- Other

### Fixed

* A bug

## [1.0.0] - 2026-12-12

### Added

- First
`)
	rs := Parse(md)
	if len(rs) != 2 {
		t.Fatalf("want 2 releases, got %+v", rs)
	}
	if rs[0].Version != "1.1.0" || rs[0].Date != "2027-01-02" || len(rs[0].Sections) != 2 {
		t.Fatalf("bad first release %+v", rs[0])
	}
	if rs[0].Sections[0].Items[0] != "New thing that wraps." || rs[0].Sections[1].Title != "Fixed" {
		t.Fatalf("bad sections %+v", rs[0].Sections)
	}
	if rs[1].Version != "1.0.0" || rs[1].Sections[0].Items[0] != "First" {
		t.Fatalf("bad second release %+v", rs[1])
	}
}

func TestRepositoryChangelogParses(t *testing.T) {
	rs := Parse(minimanager.Changelog)
	dated := 0
	for _, r := range rs {
		if r.Version == "" || len(r.Sections) == 0 {
			t.Fatalf("CHANGELOG.md has an invalid release: %+v", r)
		}
		if r.Date != "" {
			dated++
		}
	}
	if dated == 0 {
		t.Fatalf("CHANGELOG.md has no released versions: %+v", rs)
	}
}
