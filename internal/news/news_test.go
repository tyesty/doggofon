package news

import (
	"os"
	"regexp"
	"testing"
	"time"
)

// Every version has to say here what people get from it. If that is nothing, it says so with two
// empty lists.
func TestEveryVersionHasNews(t *testing.T) {
	log, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	var versions []string
	for _, m := range regexp.MustCompile(`(?m)^## (\d+\.\d+\.\d+)$`).FindAllSubmatch(log, -1) {
		versions = append(versions, string(m[1]))
	}
	if len(versions) == 0 {
		t.Fatal("CHANGELOG.md names no version")
	}
	for i, v := range versions {
		if i >= len(entries) || entries[i].Version != v {
			t.Fatalf("internal/news/news.json says nothing about %s, or not in the order of CHANGELOG.md", v)
		}
	}
	if len(entries) != len(versions) {
		t.Errorf("%d versions in news.json, %d in CHANGELOG.md", len(entries), len(versions))
	}
}

func TestNewsInBothLanguages(t *testing.T) {
	for _, e := range entries {
		if _, err := time.Parse(time.DateOnly, e.Date); err != nil {
			t.Errorf("%s: %v", e.Version, err)
		}
		if e.De == nil || e.En == nil || len(e.De) != len(e.En) {
			t.Errorf("%s: %d in German, %d in English", e.Version, len(e.De), len(e.En))
		}
	}
	if de, en := In("de"), In("en"); len(de) == 0 || de[0].Items[0] == en[0].Items[0] {
		t.Error("the languages do not differ")
	}
}
