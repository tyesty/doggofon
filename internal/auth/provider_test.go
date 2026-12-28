package auth

import "testing"

func TestTheProviderIsNamedOnlyWhenThereIsOne(t *testing.T) {
	for want, c := range map[string]Config{"": {ProviderName: "Pocket ID"}, "Pocket ID": {Issuer: "https://id.example.com", ProviderName: "Pocket ID"}, "OpenID Connect": {Issuer: "https://id.example.com"}} {
		if got := (&Auth{cfg: c}).Provider(); got != want {
			t.Errorf("%q instead of %q", got, want)
		}
	}
}
