// Package text holds what Doggofon says itself: states, notifications and names of kinds.
package text

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/tyesty/doggofon/internal/sound"
)

//go:embed de.json
var de []byte

//go:embed en.json
var en []byte

// Fallback is used for languages Doggofon does not speak.
const Fallback = "en"

// dog is the name that stands for {dog} in every text.
var dog atomic.Value

// SetDog changes the name of the dog.
func SetDog(name string) { dog.Store(name) }

// Dog is the name of the dog; empty until somebody sets one.
func Dog() string {
	s, _ := dog.Load().(string)
	return s
}

// name is what a text calls the dog. Without a name the word for a dog stands there like one.
func name(lang string) string {
	if s := Dog(); s != "" {
		return s
	}
	return texts[Lang(lang)]["dog"]
}

func fill(lang, s string) string { return strings.ReplaceAll(s, "{dog}", name(lang)) }

var texts = map[string]map[string]string{"de": load(de), "en": load(en)}

func load(raw []byte) map[string]string {
	m := map[string]string{}
	if err := json.Unmarshal(raw, &m); err != nil {
		panic(err)
	}
	return m
}

// Lang reduces a language or an Accept-Language header to one Doggofon speaks. The first one counts.
func Lang(header string) string {
	first, _, _ := strings.Cut(header, ",")
	code, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(first)), "-")
	code, _, _ = strings.Cut(code, ";")
	if texts[code] == nil {
		return Fallback
	}
	return code
}

// Get returns a text; an unknown key returns "".
func Get(lang, key string, args ...any) string {
	s := texts[Lang(lang)][key]
	if len(args) > 0 {
		return fmt.Sprintf(strings.ReplaceAll(s, "{dog}", strings.ReplaceAll(name(lang), "%", "%%")), args...)
	}
	return fill(lang, s)
}

// Has tells whether there is a text.
func Has(lang, key string) bool { return texts[Lang(lang)][key] != "" }

// Duration says a length in at most two units.
func Duration(lang string, seconds int) string {
	h, m, s := seconds/3600, seconds%3600/60, seconds%60
	switch {
	case h > 0 && m > 0:
		return Get(lang, "unit.h", h) + " " + Get(lang, "unit.min", m)
	case h > 0:
		return Get(lang, "unit.h", h)
	case m > 0 && s > 0 && m < 10:
		return Get(lang, "unit.min", m) + " " + Get(lang, "unit.s", s)
	case m > 0:
		return Get(lang, "unit.min", m)
	}
	return Get(lang, "unit.s", s)
}

// Sound is the name of a sound group, or "".
func Sound(lang, id string) string {
	g, _ := sound.Find(id)
	return g.Names[Lang(lang)]
}

// Mood says what the dog is doing in a short sentence.
func Mood(lang, kind string) string {
	if g, ok := sound.Find(kind); ok {
		return fill(lang, g.Push[Lang(lang)])
	}
	return Get(lang, "mood."+kind)
}

// Push is the headline of a notification.
func Push(lang, kind string) string {
	if g, ok := sound.Find(kind); ok {
		return fill(lang, g.Push[Lang(lang)])
	}
	return Get(lang, "push."+kind)
}
