package text

import "testing"

// Nobody has set a name yet: the texts still read well, in the language of the reader.
func TestTextsWithoutAName(t *testing.T) {
	SetDog("")
	for lang, want := range map[string]string{"de": "Hund ist allein", "en": "Dog is alone", "fr": "Dog is alone"} {
		if got := Get(lang, "alone"); got != want {
			t.Errorf("%s: got %q, want %q", lang, got, want)
		}
	}
	if got := Get("de", "report.title", "2 Std."); got != "Hund war 2 Std. allein" {
		t.Errorf("got %q", got)
	}
}
