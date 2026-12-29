// Package news tells people what a new version brings them. CHANGELOG.md is for whoever runs the
// server and lists everything; here is only what people notice, in their language.
package news

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed news.json
var raw []byte

// Release is what one version brought, the newest first.
type Release struct {
	Version string   `json:"version"`
	Date    string   `json:"date"`
	Items   []string `json:"items"`
}

type entry struct {
	Version, Date string
	De, En        []string
}

var entries = func() []entry {
	var list []entry
	if err := json.Unmarshal(raw, &list); err != nil {
		panic(fmt.Sprintf("news.json: %v", err)) // the tests read it, too
	}
	return list
}()

// In lists the versions that brought something people notice.
func In(lang string) []Release {
	out := []Release{}
	for _, e := range entries {
		items := e.En
		if lang == "de" {
			items = e.De
		}
		if len(items) > 0 {
			out = append(out, Release{e.Version, e.Date, items})
		}
	}
	return out
}
