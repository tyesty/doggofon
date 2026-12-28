package text

import (
	"testing"

	"github.com/tyesty/doggofon/internal/sound"
)

func TestBothLanguagesSayEverything(t *testing.T) {
	for k := range texts["de"] {
		if texts["en"][k] == "" {
			t.Errorf("en lacks %s", k)
		}
	}
	if len(texts["de"]) != len(texts["en"]) {
		t.Error("the languages differ")
	}
	for _, g := range sound.Groups() {
		for lang := range texts {
			if Sound(lang, g.ID) == "" || Mood(lang, g.ID) == "" {
				t.Errorf("%s in %s", g.ID, lang)
			}
		}
	}
}

func TestLang(t *testing.T) {
	for in, want := range map[string]string{"de-DE,de;q=0.9,en;q=0.8": "de", "de": "de", "en-US": "en", "fr": "en", "": "en", "de;q=1": "de"} {
		if got := Lang(in); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
}

func TestTheDogHasAName(t *testing.T) {
	SetDog("Bello")
	defer SetDog("")
	if got := Mood("de", "bark") + ", " + Mood("en", "resting") + ", " + Push("de", "asleep"); got != "Bello bellt, Bello is resting, Bello schläft wohl" {
		t.Error(got)
	}
}
