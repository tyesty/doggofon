package server

import "testing"

func TestVersionInState(t *testing.T) {
	s, _ := hosted(t)
	s.opt.Version, s.opt.AppVersion = "1.2.3", "1.2.0"
	if v := s.state("de"); v.Version != "1.2.3" || v.AppVersion != "1.2.0" {
		t.Errorf("version %q, app %q", v.Version, v.AppVersion)
	}
}
