package server

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/text"
	"github.com/tyesty/doggofon/internal/watch"
)

const (
	maxName   = 60 // characters of a session's name
	maxLabel  = 30 // characters of a label
	maxLabels = 10 // labels of one event
	maxFound  = 200
)

var errName = errors.New("bad name")

// tidy trims a name and joins its words with single spaces.
func tidy(s string, most int) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > most || strings.ContainsFunc(s, unicode.IsControl) {
		return "", errName
	}
	return s, nil
}

func (s *Server) nameSession(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if !decode(w, r, &in) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	name, err := tidy(in.Name, maxName)
	if err != nil {
		fail(w, http.StatusBadRequest, "name_too_long")
		return
	}
	if err := s.db.NameSession(id, name); err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// label checks and stores the labels of an event.
func (s *Server) label(event int64, names []string) ([]string, error) {
	var list []string
	for _, n := range names {
		n, err := tidy(n, maxLabel)
		if err != nil {
			return nil, err
		}
		if n != "" {
			list = append(list, n)
		}
	}
	if len(list) > maxLabels {
		return nil, errName
	}
	b, err := s.bout(event)
	if err != nil {
		return nil, err
	}
	// The recording people see carries the labels for all cameras.
	list, err = s.db.SetLabels(b.ID, list)
	for _, p := range b.Parts {
		if err == nil && p.ID != b.ID && len(p.Labels) > 0 {
			_, err = s.db.SetLabels(p.ID, nil)
		}
	}
	return list, err
}

// bout returns what an event belongs to.
func (s *Server) bout(event int64) (watch.Bout, error) {
	e, err := s.db.Event(event)
	if err != nil {
		return watch.Bout{}, err
	}
	events, err := s.db.Events(e.SessionID)
	if err != nil {
		return watch.Bout{}, err
	}
	for _, b := range watch.Bouts(events) {
		if slices.ContainsFunc(b.Parts, func(p store.Event) bool { return p.ID == event }) {
			return b, nil
		}
	}
	return watch.Bout{}, store.ErrNotFound
}

// allBouts lists the events of all sessions, newest first.
func (s *Server) allBouts() ([]watch.Bout, error) {
	events, err := s.db.AllEvents()
	if err != nil {
		return nil, err
	}
	list := watch.Bouts(events)
	slices.SortStableFunc(list, func(a, b watch.Bout) int { return b.Start.Compare(a.Start) })
	return list, nil
}

func (s *Server) setLabels(w http.ResponseWriter, r *http.Request) {
	var in struct{ Labels []string }
	if !decode(w, r, &in) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	list, err := s.label(id, in.Labels)
	switch {
	case errors.Is(err, errName):
		fail(w, http.StatusBadRequest, "bad_label")
	case err != nil:
		failErr(w, err)
	default:
		reply(w, map[string][]string{"labels": list})
	}
}

func (s *Server) labels(w http.ResponseWriter, r *http.Request) {
	list, err := s.db.Labels()
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, list)
}

// kindName is what an event is called in a language.
func kindName(lang, kind string) string {
	if n := text.Sound(lang, kind); n != "" {
		return n
	}
	return text.Get(lang, "reaction."+kind)
}

// eventName is what an event is called. Movement is only the dog's when it was recognised.
func eventName(lang string, e watch.Bout) string {
	if e.Kind == watch.KindMoving && !e.Dog {
		return text.Get(lang, "reaction.motion")
	}
	if watch.IsGap(e.Kind) {
		if len(e.Kinds) > 1 {
			return text.Get(lang, "gap.no_signal")
		}
		return text.Get(lang, "gap."+e.Kind)
	}
	names := make([]string, len(e.Kinds))
	for i, k := range e.Kinds {
		if names[i] = kindName(lang, k); i > 0 {
			names[i] = strings.ToLower(names[i])
		}
	}
	return strings.Join(names, ", ")
}

// find returns the sessions and events that contain every word, newest first, and whether there
// are more. A word may stand in the session's name, but an event needs a hit of its own: "concert
// barks" finds the barking during the concert, "concert" alone only the concert.
func (s *Server) find(lang, query, label string) (sessions []store.Session, events []watch.Bout, more bool, err error) {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 && label == "" {
		return nil, nil, false, nil
	}
	all, err := s.db.Sessions(-1)
	if err != nil {
		return nil, nil, false, err
	}
	names := map[int64]string{}
	for _, v := range all {
		names[v.ID] = strings.ToLower(v.Name)
		has := func(w string) bool { return strings.Contains(names[v.ID], w) }
		if label == "" && !slices.ContainsFunc(words, func(w string) bool { return !has(w) }) {
			sessions = append(sessions, v)
		}
	}
	list, err := s.allBouts()
	if err != nil {
		return nil, nil, false, err
	}
	for _, e := range list {
		if watch.IsGap(e.Kind) || label != "" && !slices.ContainsFunc(e.Labels, func(l string) bool { return strings.EqualFold(l, label) }) {
			continue
		}
		own := strings.ToLower(eventName(lang, e) + "\n" + strings.Join(e.Labels, "\n"))
		hits, missing := 0, false
		for _, w := range words {
			if strings.Contains(own, w) {
				hits++
			} else if !strings.Contains(names[e.SessionID], w) {
				missing = true
			}
		}
		if missing || hits == 0 && label == "" {
			continue
		}
		if len(events) == maxFound {
			return sessions, events, true, nil
		}
		events = append(events, e)
	}
	return sessions, events, false, nil
}

// foundJSON is an event together with the session it belongs to.
type foundJSON struct {
	eventJSON
	Session     int64  `json:"session"`
	SessionName string `json:"sessionName"`
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sessions, events, more, err := s.find(lang(r), q.Get("q"), q.Get("label"))
	if err != nil {
		failErr(w, err)
		return
	}
	out := struct {
		Sessions []sessionRow `json:"sessions"`
		Events   []foundJSON  `json:"events"`
		More     bool         `json:"more"`
	}{[]sessionRow{}, []foundJSON{}, more}
	for _, v := range sessions {
		row, err := s.row(v)
		if err != nil {
			failErr(w, err)
			return
		}
		out.Sessions = append(out.Sessions, row)
	}
	suggest, err := s.suggester(lang(r))
	if err != nil {
		failErr(w, err)
		return
	}
	names, cameras := map[int64]string{}, map[int64]map[string]string{}
	for _, e := range events {
		if _, ok := names[e.SessionID]; !ok {
			v, err := s.db.Session(e.SessionID)
			if err != nil {
				failErr(w, err)
				return
			}
			names[e.SessionID] = v.Name
			if cameras[e.SessionID], err = s.db.SessionCameras(e.SessionID); err != nil {
				failErr(w, err)
				return
			}
		}
		j := toEvent(e, lang(r), cameras[e.SessionID])
		j.Suggested = suggest(e)
		out.Events = append(out.Events, foundJSON{j, e.SessionID, names[e.SessionID]})
	}
	reply(w, out)
}
