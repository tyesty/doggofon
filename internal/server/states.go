package server

import (
	"errors"
	"net/http"
	"slices"

	"github.com/tyesty/doggofon/internal/text"
	"github.com/tyesty/doggofon/internal/watch"
)

type ratedJSON struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Calm is how it counts now, Own how it counts with the profile "own".
	Calm bool `json:"calm"`
	Own  bool `json:"own"`
}

type namedJSON struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type profileJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

type stateRuleJSON struct {
	watch.State
	// Notify is the same choice as among the reactions.
	Notify bool `json:"notify"`
}

type statesJSON struct {
	Profile  string        `json:"profile"`
	Profiles []profileJSON `json:"profiles"`
	// Rated are the things Doggofon notices and how they count.
	Rated []ratedJSON     `json:"rated"`
	Own   []stateRuleJSON `json:"own"`
	// Templates are states to start from, Kinds is what a state can be about.
	Templates []stateRuleJSON `json:"templates"`
	Kinds     []namedJSON     `json:"kinds"`
	MaxStates int             `json:"maxStates"`
	// Times and Minutes are the numbers to choose from.
	Times   []int `json:"times"`
	Minutes []int `json:"minutes"`
}

func (s *Server) getStates(w http.ResponseWriter, r *http.Request) {
	st, l := s.hub.States(), lang(r)
	own := st
	own.Profile = watch.ProfileOwn
	out := statesJSON{Profile: st.Profile, Own: []stateRuleJSON{}, MaxStates: watch.MaxStates,
		Times: []int{2, 3, 4, 5, 6, 8, 10}, Minutes: []int{1, 2, 5, 10, 15, 20, 30, 45, 60, 90, 120}}
	if out.Profile == "" {
		out.Profile = watch.ProfileBalanced
	}
	for _, p := range watch.Profiles() {
		out.Profiles = append(out.Profiles, profileJSON{p, text.Get(l, "profile."+p), text.Get(l, "profile."+p+".text")})
	}
	for _, k := range watch.Rated() {
		out.Rated = append(out.Rated, ratedJSON{k, text.Get(l, "state."+k), st.IsCalm(k), own.IsCalm(k)})
	}
	for _, k := range watch.Conditions() {
		out.Kinds = append(out.Kinds, namedJSON{k, text.Get(l, "state."+k)})
	}
	for _, t := range watch.Templates() {
		t.Name = text.Get(l, "template."+t.ID)
		out.Templates = append(out.Templates, stateRuleJSON{t.State, t.Notify})
	}
	rules := s.hub.Rules()
	for _, o := range st.Own {
		out.Own = append(out.Own, stateRuleJSON{o, slices.ContainsFunc(rules, func(r watch.Rule) bool { return r.Kind == o.Kind() && r.Value == watch.ReactNotify })})
	}
	reply(w, out)
}

// setStates replaces all states. When several apply, the first one wins, so restless ones go first:
// nobody has to think about the order.
func (s *Server) setStates(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Profile string
		Calm    map[string]bool
		Own     []stateRuleJSON
	}
	if !decode(w, r, &in) {
		return
	}
	slices.SortStableFunc(in.Own, func(a, b stateRuleJSON) int {
		switch {
		case a.Calm == b.Calm:
			return 0
		case b.Calm:
			return -1
		}
		return 1
	})
	st := watch.States{Profile: in.Profile, Calm: in.Calm}
	for _, o := range in.Own {
		st.Own = append(st.Own, o.State)
	}
	now, err := s.hub.SetStates(st)
	for i := 0; err == nil && i < len(now.Own); i++ {
		value := watch.ReactOff
		if in.Own[i].Notify {
			value = watch.ReactNotify
		}
		err = s.hub.SetRule(now.Own[i].Kind(), value)
	}
	switch {
	case errors.Is(err, watch.ErrState):
		fail(w, http.StatusBadRequest, "bad_state")
	case err != nil:
		failErr(w, err)
	default:
		s.getStates(w, r)
	}
}
