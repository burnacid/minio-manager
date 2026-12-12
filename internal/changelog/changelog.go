// Package changelog parses a "Keep a Changelog" style Markdown file.
package changelog

import (
	"bufio"
	"bytes"
	"regexp"
	"strings"
)

// Section is a group of changes such as "Added" or "Fixed".
type Section struct {
	Title string   `json:"title"`
	Items []string `json:"items"`
}

// Release is one version entry.
type Release struct {
	Version  string    `json:"version"`
	Date     string    `json:"date,omitempty"`
	Sections []Section `json:"sections"`
}

var releaseRe = regexp.MustCompile(`^##\s+\[?([^\]\s]+)\]?(?:\s*-\s*(\S+))?`)

// Parse returns the releases in file order. Empty releases (such as an empty
// "Unreleased" heading) are left out.
func Parse(md []byte) []Release {
	var out []Release
	var cur *Release
	var sec *Section
	flush := func() {
		if cur != nil && len(cur.Sections) > 0 {
			out = append(out, *cur)
		}
	}
	sc := bufio.NewScanner(bytes.NewReader(md))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t\r")
		switch {
		case strings.HasPrefix(line, "## "):
			flush()
			m := releaseRe.FindStringSubmatch(line)
			cur, sec = &Release{Sections: []Section{}}, nil
			if m != nil {
				cur.Version, cur.Date = m[1], m[2]
			}
		case strings.HasPrefix(line, "### ") && cur != nil:
			cur.Sections = append(cur.Sections, Section{Title: strings.TrimSpace(line[4:]), Items: []string{}})
			sec = &cur.Sections[len(cur.Sections)-1]
		case (strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ")) && sec != nil:
			sec.Items = append(sec.Items, strings.TrimSpace(line[2:]))
		case strings.HasPrefix(line, "  ") && sec != nil && len(sec.Items) > 0 && strings.TrimSpace(line) != "":
			// continuation of a wrapped list item
			sec.Items[len(sec.Items)-1] += " " + strings.TrimSpace(line)
		}
	}
	flush()
	return out
}
