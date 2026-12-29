// Package server offers the HTTP API and the web interface.
package server

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/time/rate"

	"github.com/tyesty/doggofon/internal/auth"
	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/media"
	"github.com/tyesty/doggofon/internal/news"
	"github.com/tyesty/doggofon/internal/push"
	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/text"
	"github.com/tyesty/doggofon/internal/watch"
	"github.com/tyesty/doggofon/internal/webui"
)

// Options configures the server.
type Options struct {
	// Version is the release that runs.
	Version string
	// AppVersion is the newest release of the apps, "" when unknown.
	AppVersion string
	// Key is the secret behind the camera keys; empty when no phone can reach Doggofon.
	Key string
	// LANPort is the HTTPS port for phones when Doggofon runs on a Mac.
	LANPort int
	// PublicURL is where Doggofon is reached when it runs behind a proxy.
	PublicURL string
	// AppURL is where people get the app.
	AppURL string
	// Auth signs people in; nil when Doggofon only listens on this machine.
	Auth *auth.Auth
	// Cameras are the kinds of cameras.
	Cameras *camera.Registry
	// VoiceDir holds the recordings that can be played to the dog.
	VoiceDir string
	// FFmpeg is the program that converts them.
	FFmpeg string
	// ICE helps live video through other networks; nil keeps it at home.
	ICE *ICE
	// Notifier sends to the app.
	Notifier *Notifier
	// Relay is set when Doggofon has no key of Apple of its own and gets its tokens elsewhere.
	Relay *push.Relay
	// RelayURL and RelaySecret are set where the servers of a relay are managed.
	RelayURL, RelaySecret string
}

// Server connects hub, store and go2rtc with the web interface.
type Server struct {
	stills sync.Mutex
	opt    Options
	hub    *watch.Hub
	db     *store.Store
	media  *media.Manager
	// voices holds the recordings for the dog, ffmpeg converts them.
	voices, ffmpeg string
	filming        filming
	offers         offers
	introducing    sync.Mutex
}

// New creates the server.
func New(opt Options, hub *watch.Hub, db *store.Store, m *media.Manager) *Server {
	return &Server{opt: opt, hub: hub, db: db, media: m, voices: opt.VoiceDir, ffmpeg: opt.FFmpeg}
}

// Local is the handler for this machine only.
func (s *Server) Local() http.Handler { return localOnly(s.routes()) }

// Guarded is the handler for everything that others can reach.
func (s *Server) Guarded() http.Handler { return s.guard(s.adminsOnly(s.routes())) }

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) { reply(w, s.state(lang(r))) })
	mux.HandleFunc("GET /api/live", s.live)
	mux.HandleFunc("GET /api/setup", s.setup)
	mux.HandleFunc("GET /api/news", func(w http.ResponseWriter, r *http.Request) { reply(w, news.In(lang(r))) })
	mux.HandleFunc("PUT /api/settings", s.setSettings)
	mux.HandleFunc("GET /api/reactions", s.reactions)
	mux.HandleFunc("PUT /api/reactions/{kind}", s.setReaction)
	mux.HandleFunc("GET /api/states", s.getStates)
	mux.HandleFunc("PUT /api/states", s.setStates)
	mux.HandleFunc("GET /api/stats", s.stats)
	mux.HandleFunc("GET /api/clip-span", s.clipSpan)
	mux.HandleFunc("PUT /api/clip-span", s.setClipSpan)
	mux.HandleFunc("POST /api/camera-login", s.cameraLogin)
	mux.HandleFunc("GET /api/cameras/{id}/link", s.cameraLink)
	mux.HandleFunc("PUT /api/device", s.setDevice)
	mux.HandleFunc("DELETE /api/device/{token}", s.deleteDevice)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	if a := s.opt.Auth; a != nil {
		mux.HandleFunc("GET /auth/login", a.Login)
		mux.HandleFunc("GET /auth/callback", a.Callback)
		mux.HandleFunc("POST /auth/app/token", a.AppToken)
		mux.HandleFunc("POST /auth/logout", a.Logout)
		mux.HandleFunc("GET /auth/methods", a.Methods)
		a.Routes(mux)
		if a.HasAccounts() {
			s.peopleRoutes(mux)
		}
		s.pushRoutes(mux)
		mux.HandleFunc("GET /api/tokens", s.tokens)
		mux.HandleFunc("POST /api/tokens", s.addToken)
		mux.HandleFunc("DELETE /api/tokens/{id}", s.deleteToken)
		mux.HandleFunc("POST /mcp", s.mcp)
		mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusMethodNotAllowed) })
	}
	mux.HandleFunc("POST /api/session/start", s.start)
	mux.HandleFunc("POST /api/session/stop", s.stop)
	mux.HandleFunc("GET /api/sessions", s.sessions)
	mux.HandleFunc("GET /api/sessions/{id}", s.session)
	mux.HandleFunc("DELETE /api/sessions/{id}", s.deleteSession)
	mux.HandleFunc("DELETE /api/sessions", s.deleteSessions)
	mux.HandleFunc("PUT /api/sessions/{id}", s.nameSession)
	mux.HandleFunc("PUT /api/sessions/{id}/archive", s.archiveSession)
	mux.HandleFunc("PUT /api/events/{id}/labels", s.setLabels)
	mux.HandleFunc("GET /api/labels", s.labels)
	mux.HandleFunc("GET /api/progress", s.progress)
	mux.HandleFunc("GET /api/training", s.training)
	mux.HandleFunc("PUT /api/training", s.setTraining)
	mux.HandleFunc("GET /api/sessions/{id}/report", s.report)
	mux.HandleFunc("GET /api/soothe", s.soothe)
	mux.HandleFunc("PUT /api/soothe", s.setSoothe)
	mux.HandleFunc("POST /api/voices", s.addVoice)
	mux.HandleFunc("DELETE /api/voices/{voice}", s.deleteVoice)
	mux.HandleFunc("GET /api/voices/{voice}", s.voice)
	mux.HandleFunc("POST /api/cameras/{id}/play", s.play)
	mux.HandleFunc("GET /api/cameras/{id}/calls", s.calls)
	mux.HandleFunc("GET /api/cameras/{id}/voices/{voice}", s.voice)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("GET /api/sessions/{id}/clips/{event}", s.clip)
	mux.HandleFunc("GET /api/sessions/{id}/clips/{event}/still", s.still)
	mux.HandleFunc("POST /api/cameras", s.addCamera)
	mux.HandleFunc("PUT /api/cameras/{id}", s.renameCamera)
	mux.HandleFunc("DELETE /api/cameras/{id}", s.deleteCamera)
	mux.HandleFunc("PUT /api/cameras/{id}/battery", s.battery)
	mux.HandleFunc("GET /api/cameras/{id}/picture", s.picture)
	mux.HandleFunc("GET /api/notices/{id}/picture", s.noticePicture)
	mux.HandleFunc("GET /api/cameras/{id}/live.m3u8", s.playlist)
	mux.HandleFunc("GET /api/cameras/{id}/live/{segment}", s.segment)
	s.steerRoutes(mux)
	mux.HandleFunc("GET /api/cameras/{id}/ice", s.ice)
	mux.HandleFunc("POST /api/cameras/{id}/watch", func(w http.ResponseWriter, r *http.Request) { s.offer(w, r, false) })
	mux.HandleFunc("POST /api/cameras/{id}/publish", func(w http.ResponseWriter, r *http.Request) { s.offer(w, r, true) })
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, http.StatusNotFound, "not_found") })
	mux.Handle("/", webui.Handler())
	guard := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; media-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
		if strings.HasPrefix(s.opt.PublicURL, "https://") {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		// Nobody may keep a connection busy with a request that never ends.
		if r.ContentLength != 0 {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(bodyTime))
		}
		if err := guard.Check(r); err != nil {
			fail(w, http.StatusForbidden, "cross_origin")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// bodyTime is enough for a voice recording over a slow connection.
const bodyTime = 2 * time.Minute

type sessionJSON struct {
	ID    int64      `json:"id"`
	Start time.Time  `json:"start"`
	End   *time.Time `json:"end"`
	// Target is how many seconds a training is meant to last, 0 for none.
	Target int `json:"target"`
}

func toSession(v store.Session) sessionJSON {
	j := sessionJSON{ID: v.ID, Start: v.Start, Target: int(v.Target / time.Second)}
	if !v.End.IsZero() {
		j.End = &v.End
	}
	return j
}

type stateJSON struct {
	Now     time.Time    `json:"now"`
	Cameras []cameraJSON `json:"cameras"`
	Session *sessionJSON `json:"session"`
	Mood    moodJSON     `json:"mood"`
	Dog     string       `json:"dog"`
	// Focus is the camera on which something is happening, "" while there is no picture.
	Focus string `json:"focus"`
	// Version is the release that runs.
	Version string `json:"version"`
	// AppVersion is the newest release of the apps, "" when unknown.
	AppVersion string `json:"appVersion"`
}

// cameraJSON adds the names of what the camera hears.
type cameraJSON struct {
	watch.CameraStatus
	HeardName  string   `json:"heardName"`
	OtherNames []string `json:"otherNames"`
	KindName   string   `json:"kindName"`
	// Publishes is set when a phone has to be connected that films for this camera.
	Publishes bool `json:"publishes"`
}

// moodJSON is what the dog is doing, in words and with the tone that gives it its color.
type moodJSON struct {
	Kind  string    `json:"kind"`
	Tone  string    `json:"tone"`
	Text  string    `json:"text"`
	Since time.Time `json:"since"`
}

func toMood(m watch.Mood, lang string) moodJSON {
	return moodJSON{m.Kind, moodTone(m), moodText(lang, m), m.Since}
}

// moodText says what the dog is doing, in people's own words if the state is theirs.
func moodText(lang string, m watch.Mood) string {
	if m.Name != "" {
		return m.Name
	}
	return text.Mood(lang, m.Kind)
}

// moodTone looks calm for everything that people regard as calm.
func moodTone(m watch.Mood) string {
	switch {
	case m.Calm:
		return "calm"
	case m.Name != "":
		return "sound"
	}
	return tone(m.Kind)
}

// tone sorts a kind of episode or mood: sound, motion, calm, gap or other.
func tone(kind string) string {
	switch {
	case kind == watch.KindMoving:
		return "motion"
	case kind == watch.MoodResting || kind == watch.MoodAsleep:
		return "calm"
	case kind == watch.MoodUnknown || watch.IsGap(kind):
		return "gap"
	case sound.IsDog(kind):
		return "sound"
	}
	return "other"
}

// lang is the language the browser or the app asks for.
func lang(r *http.Request) string { return text.Lang(r.Header.Get("Accept-Language")) }

func (s *Server) state(lang string) stateJSON {
	cams, run := s.hub.Snapshot()
	st := stateJSON{Now: time.Now(), Cameras: []cameraJSON{}, Mood: toMood(s.hub.Mood(), lang), Dog: text.Dog(), Focus: s.hub.Focus(), Version: s.opt.Version, AppVersion: s.opt.AppVersion}
	for _, c := range cams {
		j := cameraJSON{c, text.Sound(lang, c.Heard), []string{}, cameraKind(lang, c.Kind), s.opt.Cameras.Info(c.Kind).Publishes}
		for _, o := range c.Others {
			j.OtherNames = append(j.OtherNames, kindName(lang, o))
		}
		st.Cameras = append(st.Cameras, j)
	}
	if run != nil {
		j := toSession(*run)
		st.Session = &j
	}
	return st
}

// live pushes the state once a second.
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx must pass every line on at once
	rc := http.NewResponseController(w)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for s.stillIn(r) { // somebody may be removed meanwhile
		data, err := json.Marshal(s.state(lang(r)))
		if err != nil {
			return
		}
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil || rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

// setup tells the interface what can be configured, so it holds no lists of its own.
func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Kinds []kindJSON `json:"kinds"`
		User  *auth.User `json:"user"`
		Admin bool       `json:"admin"`
		Dog   string     `json:"dog"`
		// People is set when Doggofon has accounts of its own.
		People bool `json:"people"`
		// Provider is what the sign-in provider is called, "" without one.
		Provider string `json:"provider"`
		// AppURL is where people get the app, "" when nobody said so.
		AppURL string `json:"appURL"`
		// Servers is set where the servers of a relay are managed.
		Servers bool `json:"servers"`
		// PushMissing asks the app of an admin to introduce this server to the relay.
		PushMissing bool `json:"pushMissing"`
	}{Kinds: s.cameraKinds(lang(r)), Admin: s.admin(r), Dog: text.Dog(), AppURL: s.opt.AppURL, Servers: s.relays(), PushMissing: s.pushMissing()}
	if s.opt.Auth != nil {
		out.People, out.Provider = s.opt.Auth.HasAccounts(), s.opt.Auth.Provider()
		out.User = s.opt.Auth.User(r)
	}
	reply(w, out)
}

// SettingDog is the name of the dog.
const SettingDog = "dog"

// admin tells whether the request may change settings. On a Mac without sign-in everybody may.
func (s *Server) admin(r *http.Request) bool {
	if s.opt.Auth == nil {
		return true
	}
	u := s.opt.Auth.User(r)
	return u != nil && u.Admin
}

func (s *Server) setSettings(w http.ResponseWriter, r *http.Request) {
	var in struct{ Dog string }
	if !decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Dog)
	if name == "" || utf8.RuneCountInString(name) > 30 || strings.ContainsFunc(name, unicode.IsControl) {
		fail(w, http.StatusBadRequest, "dog_required")
		return
	}
	if err := s.db.SetSetting(SettingDog, name); err != nil {
		failErr(w, err)
		return
	}
	text.SetDog(name)
	s.hub.Refresh()
	w.WriteHeader(http.StatusNoContent)
}

type reactionJSON struct {
	watch.Rule
	Name string `json:"name"`
}

// reactions lists what Doggofon notices, with the possible reactions and the chosen one.
func (s *Server) reactions(w http.ResponseWriter, r *http.Request) {
	out := []reactionJSON{}
	for _, v := range s.hub.Rules() {
		name := v.Name
		if name == "" {
			name = kindName(lang(r), v.Kind)
		}
		out = append(out, reactionJSON{v, name})
	}
	reply(w, out)
}

func (s *Server) setReaction(w http.ResponseWriter, r *http.Request) {
	var in struct{ Value string }
	if !decode(w, r, &in) {
		return
	}
	switch err := s.hub.SetRule(r.PathValue("kind"), in.Value); {
	case errors.Is(err, watch.ErrReaction):
		fail(w, http.StatusBadRequest, "bad_request")
	case err != nil:
		failErr(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// clipSpan tells how much a clip shows before and after an event, and what can be chosen.
func (s *Server) clipSpan(w http.ResponseWriter, r *http.Request) {
	reply(w, struct {
		watch.ClipSpan
		Max int `json:"max"`
	}{s.hub.ClipSpan(), watch.ClipSpanMax})
}

func (s *Server) setClipSpan(w http.ResponseWriter, r *http.Request) {
	var in struct{ Before, After *int }
	if !decode(w, r, &in) {
		return
	}
	if in.Before == nil || in.After == nil {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	switch err := s.hub.SetClipSpan(watch.ClipSpan{Before: *in.Before, After: *in.After}); {
	case errors.Is(err, watch.ErrClipSpan):
		fail(w, http.StatusBadRequest, "bad_request")
	case err != nil:
		failErr(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

var deviceKind = regexp.MustCompile(`^(activity(:[0-9]{1,15})?)?$`)

// setDevice registers an iPhone for notifications or a Live Activity; it belongs to the sign-in
// of the app.
func (s *Server) setDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token   string
		Sandbox bool
		Kind    string
	}
	if !decode(w, r, &in) {
		return
	}
	if _, err := hex.DecodeString(in.Token); err != nil || len(in.Token) < 32 || len(in.Token) > 400 || !deviceKind.MatchString(in.Kind) || s.opt.Auth == nil {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err := s.db.SetDevice(store.Device{Token: in.Token, Sandbox: in.Sandbox, Kind: in.Kind, Lang: lang(r)}, s.opt.Auth.SessionHash(r)); err != nil {
		failErr(w, err)
		return
	}
	if strings.HasPrefix(in.Kind, activityKind+":") {
		s.hub.Refresh()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	if err := s.db.DeleteDevice(r.PathValue("token")); err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	var in struct{ Target int }
	// Without a body it is an ordinary session.
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	if in.Target < 0 || in.Target > maxGoal {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	v, err := s.hub.StartSession(time.Duration(in.Target) * time.Second)
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, toSession(v))
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	v, err := s.hub.StopSession()
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, toSession(v))
}

type sessionRow struct {
	sessionJSON
	Name    string        `json:"name"`
	Labels  []string      `json:"labels"`
	Summary watch.Summary `json:"summary"`
	// Archived sessions are not in the history any more.
	Archived bool `json:"archived"`
}

func (s *Server) toRow(v store.Session, events []store.Event) sessionRow {
	row := sessionRow{toSession(v), v.Name, []string{}, s.summarize(v, events), v.Archived}
	for _, e := range events {
		for _, l := range e.Labels {
			if !slices.Contains(row.Labels, l) {
				row.Labels = append(row.Labels, l)
			}
		}
	}
	return row
}

func (s *Server) row(v store.Session) (sessionRow, error) {
	events, err := s.db.Events(v.ID)
	return s.toRow(v, events), err
}

func (s *Server) summarize(v store.Session, events []store.Event) watch.Summary {
	return summarize(s.db, v, events)
}

// archiveSession tidies the history. Nothing is lost by it, so a running session is the only one refused.
func (s *Server) archiveSession(w http.ResponseWriter, r *http.Request) {
	var in struct{ Archived bool }
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || !decode(w, r, &in) {
		if err != nil {
			failErr(w, store.ErrNotFound)
		}
		return
	}
	v, err := s.db.Session(id)
	if err == nil && v.End.IsZero() {
		fail(w, http.StatusConflict, "session_running")
		return
	}
	if err == nil {
		err = s.db.ArchiveSession(id, in.Archived)
	}
	if err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	list, err := s.db.SessionsIn(r.URL.Query().Has("archived"))
	if err != nil {
		failErr(w, err)
		return
	}
	out := make([]sessionRow, 0, len(list))
	for _, v := range list {
		row, err := s.row(v)
		if err != nil {
			failErr(w, err)
			return
		}
		out = append(out, row)
	}
	reply(w, out)
}

type eventJSON struct {
	ID     int64     `json:"id"`
	Camera string    `json:"camera"`
	Kind   string    `json:"kind"`
	Name   string    `json:"name"`
	Tone   string    `json:"tone"`
	Gap    bool      `json:"gap"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Peak   float64   `json:"peak"`
	Clip   bool      `json:"clip"`
	Labels []string  `json:"labels"`
	// Dog is set when the dog itself was recognised in the picture.
	Dog bool `json:"dog"`
	// Before says what was noticed shortly before a sound of the dog.
	Before []cueJSON `json:"before"`
	// Suggested is a label that would fit.
	Suggested string `json:"suggested"`
	// Views are the recordings of the cameras that noticed it, the best first.
	Views []viewJSON `json:"views"`
	// Parts say when each camera noticed it.
	Parts []partJSON `json:"parts"`
}

type viewJSON struct {
	ID     int64  `json:"id"`
	Camera string `json:"camera"`
	Name   string `json:"name"`
	Clip   bool   `json:"clip"`
}

type partJSON struct {
	Camera string    `json:"camera"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
}

type cueJSON struct {
	Name    string `json:"name"`
	Seconds int    `json:"seconds"`
}

// toEvent takes the names the cameras had at that time.
func toEvent(e watch.Bout, lang string, names map[string]string) eventJSON {
	labels := e.Labels
	if labels == nil {
		labels = []string{}
	}
	j := eventJSON{e.ID, e.CameraID, e.Kind, eventName(lang, e), tone(e.Kind), watch.IsGap(e.Kind), e.Start, e.End, e.Peak, e.Clip, labels, e.Dog, []cueJSON{}, "", []viewJSON{}, []partJSON{}}
	for _, v := range e.Views {
		j.Views = append(j.Views, viewJSON{v.ID, v.CameraID, names[v.CameraID], v.Clip})
	}
	for _, p := range e.Parts {
		j.Parts = append(j.Parts, partJSON{p.CameraID, p.Start, p.End})
	}
	for _, c := range e.Before {
		j.Before = append(j.Before, cueJSON{kindName(lang, c.Kind), c.Seconds})
	}
	return j
}

// otherJSON counts a sound that is not the dog's.
type otherJSON struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type sampleJSON struct {
	Camera string    `json:"camera"`
	At     time.Time `json:"at"`
	Level  float64   `json:"level"`
	Motion float64   `json:"motion"`
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	v, err := s.db.Session(id)
	if err != nil {
		failErr(w, err)
		return
	}
	events, err1 := s.db.Events(id)
	samples, err2 := s.db.Samples(id)
	names, err3 := s.db.SessionCameras(id)
	details, err4 := s.details(v, events, lang(r))
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		failErr(w, err)
		return
	}
	out := struct {
		sessionRow
		Cameras map[string]string `json:"cameras"`
		Events  []eventJSON       `json:"events"`
		Samples []sampleJSON      `json:"samples"`
		Others  []otherJSON       `json:"others"`
		Details detailsJSON       `json:"details"`
		// Headline is one sentence about how it went, empty while it runs or when it is unclear.
		Headline string `json:"headline"`
	}{s.toRow(v, events), names, []eventJSON{}, []sampleJSON{}, []otherJSON{}, details, ""}
	if !v.End.IsZero() {
		out.Headline = headline(lang(r), v, out.Summary)
	}
	for _, o := range out.Summary.Own {
		out.Others = append(out.Others, otherJSON{o.Name, o.Episodes})
	}
	for _, g := range sound.Groups() {
		if t := out.Summary.Totals[g.ID]; !g.Dog && t.Episodes > 0 {
			out.Others = append(out.Others, otherJSON{text.Sound(lang(r), g.ID), t.Episodes})
		}
	}
	for _, k := range []string{watch.KindTurn, watch.KindStir, watch.KindVoice} {
		if t := out.Summary.Totals[k]; t.Episodes > 0 {
			out.Others = append(out.Others, otherJSON{kindName(lang(r), k), t.Episodes})
		}
	}
	suggest, err := s.suggester(lang(r))
	if err != nil {
		failErr(w, err)
		return
	}
	for _, e := range watch.Bouts(events) {
		// A lifted head or a shadow would only hide what matters. Recordings from before that stay.
		small := e.Kind == watch.KindTurn || e.Kind == watch.KindMoving && !e.Dog
		if small && !e.Clip && len(e.Labels) == 0 {
			continue
		}
		j := toEvent(e, lang(r), names)
		j.Suggested = suggest(e)
		out.Events = append(out.Events, j)
	}
	for _, p := range samples {
		out.Samples = append(out.Samples, sampleJSON{p.CameraID, p.At, p.Level, p.Motion})
	}
	reply(w, out)
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if _, run := s.hub.Snapshot(); run != nil && run.ID == id {
		failErr(w, watch.ErrRunning)
		return
	}
	if err := s.db.DeleteSession(id); err != nil {
		failErr(w, err)
		return
	}
	if err := os.RemoveAll(s.hub.ClipDir(id)); err != nil {
		slog.Error("clips", "err", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteSessions(w http.ResponseWriter, _ *http.Request) {
	if err := s.hub.DeleteAll(); err != nil {
		failErr(w, err)
		return
	}
	slog.Info("all recordings deleted")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) clip(w http.ResponseWriter, r *http.Request) {
	session, err1 := strconv.ParseInt(r.PathValue("id"), 10, 64)
	event, err2 := strconv.ParseInt(r.PathValue("event"), 10, 64)
	if err1 != nil || err2 != nil {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, s.hub.ClipPath(session, event))
}

func (s *Server) addCamera(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Kind string
		Config     camera.Config
	}
	if !decode(w, r, &in) {
		return
	}
	c := store.Camera{ID: store.NewID("cam_"), Kind: in.Kind}
	var ok bool
	if c.Name, ok = cameraName(w, in.Name); !ok {
		return
	}
	d, err := s.opt.Cameras.Get(in.Kind)
	if err != nil || d.Info().Hidden {
		fail(w, http.StatusBadRequest, "bad_kind")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	c.Config, err = d.Check(ctx, in.Config)
	var invalid camera.Invalid
	var ask camera.Ask
	switch {
	case errors.As(err, &invalid):
		fail(w, http.StatusBadRequest, string(invalid))
		return
	case errors.As(err, &ask):
		reply(w, map[string]string{"ask": string(ask)})
		return
	}
	if err != nil {
		failErr(w, err)
		return
	}
	if err := s.db.AddCamera(c); err != nil {
		failErr(w, err)
		return
	}
	s.media.Reload()
	s.hub.Add(c)
	reply(w, map[string]string{"id": c.ID})
}

// cameraName tidies up a name, or answers that it is none.
func cameraName(w http.ResponseWriter, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		fail(w, http.StatusBadRequest, "name_required")
		return "", false
	}
	return name, true
}

func (s *Server) renameCamera(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if !decode(w, r, &in) {
		return
	}
	name, ok := cameraName(w, in.Name)
	if !ok {
		return
	}
	if err := s.hub.Rename(r.PathValue("id"), name); err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteCamera(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.hub.Remove(id); err != nil {
		failErr(w, err)
		return
	}
	if err := s.db.DeleteCamera(id); err != nil {
		failErr(w, err)
		return
	}
	s.media.Reload()
	w.WriteHeader(http.StatusNoContent)
}

// offers slows down whoever keeps asking for connections, because go2rtc keeps the failed ones for
// a while. Only cameras that exist count, so there are few.
type offers struct {
	mu   sync.Mutex
	seen map[offerKey]*rate.Limiter
}

type offerKey struct {
	camera  string
	publish bool
}

func (o *offers) allow(k offerKey) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.seen == nil {
		o.seen = map[offerKey]*rate.Limiter{}
	}
	if o.seen[k] == nil {
		o.seen[k] = rate.NewLimiter(1, 20)
	}
	return o.seen[k].Allow()
}

func (s *Server) offer(w http.ResponseWriter, r *http.Request, publish bool) {
	id := r.PathValue("id")
	kind := ""
	cams, _ := s.hub.Snapshot()
	for _, c := range cams {
		if c.ID == id {
			kind = c.Kind
		}
	}
	if kind == "" || (publish && !s.opt.Cameras.Info(kind).Publishes) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if !s.offers.allow(offerKey{id, publish}) {
		fail(w, http.StatusTooManyRequests, "too_many")
		return
	}
	sdp, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<18))
	if err != nil {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	answer, err := s.media.Offer(r.Context(), id, publish, sdp)
	if err != nil {
		slog.Debug("webrtc", "err", err)
		fail(w, http.StatusBadGateway, "no_stream")
		return
	}
	if publish && s.opt.Auth != nil {
		s.filming.set(id, s.opt.Auth.SessionHash(r))
	}
	w.Header().Set("Content-Type", "application/sdp")
	w.Write(answer)
}

// battery takes the level a filming phone reports.
func (s *Server) battery(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Level    *int
		Charging bool
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Level == nil || *in.Level < 0 || *in.Level > 100 {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err := s.hub.SetBattery(r.PathValue("id"), *in.Level, in.Charging, time.Now()); err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "bad_request")
		return false
	}
	return true
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("reply", "err", err)
	}
}

// fail answers with a code; the interface translates it.
func fail(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func failErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found")
	case errors.Is(err, watch.ErrNoCamera):
		fail(w, http.StatusConflict, "no_camera")
	case errors.Is(err, watch.ErrNoSpeaker):
		fail(w, http.StatusConflict, "no_speaker")
	case errors.Is(err, watch.ErrRunning):
		fail(w, http.StatusConflict, "session_running")
	case errors.Is(err, watch.ErrNotRunning):
		fail(w, http.StatusConflict, "no_session")
	default:
		slog.Error("request", "err", err)
		fail(w, http.StatusInternalServerError, "internal")
	}
}
