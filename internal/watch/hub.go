package watch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/capture"
	"github.com/tyesty/doggofon/internal/motion"
	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/vision"
)

var (
	// ErrNoCamera means no camera delivers a picture or sound, so nothing could be watched.
	ErrNoCamera = errors.New("no camera connected")
	// ErrRunning means the action is not possible during a session.
	ErrRunning = errors.New("session running")
	// ErrNotRunning means there is no session.
	ErrNotRunning = errors.New("no session running")
)

const (
	sampleEvery = 10 * time.Second
	// clipMax is how much of a long event a clip shows, without lead and tail.
	clipMax = 30 * time.Second
	// lookEvery is how often Doggofon looks for the dog while nothing moves.
	lookEvery = 10 * time.Second
	// lookWhenMoving is how often the records need a look while something moves.
	lookWhenMoving = 900 * time.Millisecond
	// lookWhenHeard is how often Doggofon looks while the dog is heard, to know which camera shows it.
	lookWhenHeard = 2 * time.Second
	// reportAfter leaves out sessions that somebody only started by mistake.
	reportAfter = time.Minute
)

// Hub watches all cameras and records sessions.
type Hub struct {
	ctx       context.Context
	db        *store.Store
	classes   *sound.Classifier
	ffmpeg    string
	dir       string
	streamURL func(id string) string
	// cutting lets one clip at a time be cut. When the dog howls, every camera hears it, and that many
	// encoders at once need more memory than there is.
	cutting chan struct{}
	// passed are the events of this session that got no clip, because another camera shows it better.
	passed map[int64]bool
	tuning Tuning
	// Eyes find the dog in the picture; without them every movement stays unclear.
	Eyes *vision.Finder
	// Kinds tells which cameras can be turned; nil turns none.
	Kinds *camera.Registry
	// Notify reports things somebody should know during a session. It must not block.
	Notify func(Notice)
	// Follow reports what the dog is doing whenever it changes, and once at the end of a session.
	Follow func(Update)
	// KeepClips is how long clips are kept; the timeline stays. Zero keeps them.
	KeepClips time.Duration
	// told is when people last heard about a kind of sound; all dog sounds count as one.
	told  map[string]time.Time
	rules []Rule
	// base is what Doggofon noticed, mood what people made of it.
	base, mood Mood
	states     States
	// closedOnes are the finished episodes of the running session.
	closedOnes []Episode
	news       news
	sent       Mood
	sentAt     time.Time
	started    bool

	mu      sync.Mutex
	cameras map[string]*watched
	order   []string
	session *store.Session
	work    sync.WaitGroup
	cues    cues
	// reached is set once people know that the training has reached its target.
	reached bool
	soothing
	focus focus
}

type watched struct {
	store.Camera
	tracker *Tracker
	reader  *capture.Camera
	cancel  context.CancelFunc
	done    chan struct{}
	// warned is set while people know that this camera is blind or deaf.
	warned bool
	// goodSince is since when it sees and hears without a gap.
	goodSince time.Time
	// counts is set once the camera has delivered picture and sound.
	counts  bool
	reacted map[*Episode]bool
	stored  map[*Episode]*store.Event
	sample  store.Sample
	// speakers are the devices that play what Doggofon sends to this camera.
	speakers map[chan int64]bool
	called   int64 // the recording they were last asked to play
	battery  *Battery
	// flat is set while people know that the battery is low.
	flat bool
	// treater gives treats, if the camera can.
	treater camera.Treater
	// treated is when it gave the last one.
	treated time.Time
	// latest is a recent small picture for people, from latestAt.
	latest   []byte
	latestAt time.Time
	steering
}

// Update is what the dog is doing, for a display that follows a session.
type Update struct {
	Mood
	Session store.Session
	// Started is set for the first update of a session, Repeat when nothing has changed.
	Started, Repeat bool
}

const (
	// followPause bundles quick changes, followAgain proves that Doggofon is still there.
	followPause = 10 * time.Second
	followAgain = 10 * time.Minute
	// FollowStale is when a display without news has to say that it knows nothing.
	FollowStale = 21 * time.Minute
)

// Notice is a message for the people who are out.
type Notice struct {
	// Kind is a sound group, a mood, or "lost" and "back" for the signal of a camera.
	Kind    string
	Camera  string
	Session int64
	// Picture is the ID of the camera that shows it best, "" if a picture says nothing about it.
	Picture string
	// Level is the battery in percent, for NoticeBattery.
	Level int
	// Name is what people called the state, if it is one of their own, and Calm whether it is calm.
	Name string
	Calm bool
}

const (
	// NoticeLost and NoticeBack tell about the signal of a camera.
	NoticeLost = "lost"
	NoticeBack = "back"
	// NoticeBattery means that a device that films needs a cable.
	NoticeBattery = "battery"
	// NoticeGoal means that a training has lasted as long as planned.
	NoticeGoal = "goal"
	// NoticeReport sums a session up when somebody is home again.
	NoticeReport = "report"
	// soundPause keeps a long bout of barking from becoming a flood of messages.
	soundPause = 5 * time.Minute
	// lostAfter is how long a gap lasts before it is worth a message.
	lostAfter = 40 * time.Second
	// spareAfter is the same while another camera still sees and hears. A camera that drops out for
	// a minute every now and then is no news then.
	spareAfter = 3 * time.Minute
	// backAfter is how long a lost camera has to work before people hear that it is back.
	backAfter = time.Minute
)

// CameraStatus is the live view of a camera for the API.
type CameraStatus struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Speaker tells whether the camera can play a voice right now.
	Speaker bool `json:"speaker"`
	// Battery is nil for cameras without one.
	Battery *Battery `json:"battery"`
	// Steer is nil for cameras that cannot be turned.
	Steer *Steering `json:"steer"`
	// Treat tells whether the camera can give a treat.
	Treat bool `json:"treat"`
	// Lost tells that the camera delivered in this session and now gives nothing any more.
	Lost bool `json:"lost"`
	Status
}

// NewHub prepares a hub; dir holds segments and clips.
func NewHub(ctx context.Context, db *store.Store, c *sound.Classifier, ffmpeg, dir string, streamURL func(string) string) *Hub {
	return &Hub{ctx: ctx, db: db, classes: c, ffmpeg: ffmpeg, dir: dir, streamURL: streamURL, cutting: make(chan struct{}, 1), tuning: DefaultTuning(), cameras: map[string]*watched{}, rules: defaultRules(), told: map[string]time.Time{}, base: Mood{Kind: MoodUnknown, Since: time.Now()}, mood: Mood{Kind: MoodUnknown, Since: time.Now()}}
}

// Start loads the cameras, continues an interrupted session and runs until the context ends.
func (h *Hub) Start() error {
	list, err := h.db.Cameras()
	if err != nil {
		return err
	}
	if h.states, err = LoadStates(h.db); err != nil {
		return err
	}
	if err := h.loadRules(); err != nil {
		return err
	}
	if err := h.loadSoothe(); err != nil {
		return err
	}
	now := time.Now()
	h.mu.Lock()
	switch s, err := h.db.Running(); {
	case err == nil:
		// Doggofon was not running in between: that time is a gap, not calm.
		names, err := h.db.SessionCameras(s.ID)
		if err != nil {
			h.mu.Unlock()
			return err
		}
		for id := range names {
			if _, err := h.db.AddEvent(store.Event{SessionID: s.ID, CameraID: id, Kind: KindNoPicture, Start: s.Seen, End: now}); err != nil {
				h.mu.Unlock()
				return err
			}
		}
		events, err := h.db.Events(s.ID)
		if err != nil {
			h.mu.Unlock()
			return err
		}
		h.closedOnes = Episodes(events)
		h.session = &s
		h.reached = s.Seen.Sub(s.Start) >= s.Target
	case !errors.Is(err, store.ErrNotFound):
		h.mu.Unlock()
		return err
	}
	h.mu.Unlock()
	for _, c := range list {
		h.Add(c)
	}
	h.work.Add(1)
	go h.loop()
	return nil
}

// Wait blocks until everything has stopped after the context ended.
func (h *Hub) Wait() { h.work.Wait() }

// Add starts watching a camera.
func (h *Hub) Add(c store.Camera) {
	ctx, cancel := context.WithCancel(h.ctx)
	cam := &watched{Camera: c, tracker: NewTracker(h.tuning), cancel: cancel, done: make(chan struct{}), reacted: map[*Episode]bool{}, stored: map[*Episode]*store.Event{}, speakers: map[chan int64]bool{}}
	cam.tracker.OnOpen = func(e *Episode) { h.opened(cam, e) }
	cam.tracker.OnName = func(e *Episode) { h.react(cam, e) }
	cam.tracker.OnClose = func(e *Episode) { h.closed(cam, e) }
	h.prepare(ctx, cam)
	cam.sample = store.Sample{Level: -100}
	var det motion.Detector
	var looked, moved time.Time
	var heat []uint16
	var place lair
	reader := &capture.Camera{
		FFmpeg: h.ffmpeg, URL: h.streamURL(c.ID), Dir: h.segments(c.ID),
		OnSound: func(samples []float32) {
			r, err := h.classes.Classify(samples)
			if err != nil {
				// Without a result the tracker reports missing sound after a few seconds.
				slog.Error("classify", "err", err)
				return
			}
			h.mu.Lock()
			defer h.mu.Unlock()
			now := time.Now()
			if now.Before(h.quietUntil) {
				r.Others = nil // that is Doggofon itself
			}
			for _, k := range r.Others {
				h.cues.add(k, now)
			}
			r.Others = slices.DeleteFunc(r.Others, func(k string) bool { return h.reaction(k) == ReactOff })
			cam.tracker.Sound(now, r)
			cam.sample.Level = max(cam.sample.Level, r.Level)
		},
		OnFrame: func(n int, frame []byte) {
			share := det.Add(frame)
			h.mu.Lock()
			defer h.mu.Unlock()
			now := time.Now()
			if cam.steer != nil {
				if cam.steer.Frame(det.Raw()) {
					cam.tracker.Blur(now)
					cam.pass(n, now, frame)
					cam.heat = nil
					return
				}
				if turn, _ := cam.steer.Turn(); turn != cam.turn {
					// Another view: nothing before can be compared with it.
					cam.turn, det, heat, place = turn, motion.Detector{}, nil, lair{}
					cam.pass(n, now, frame)
					cam.tracker.Blur(now)
					return
				}
			}
			cam.keep(n, now, frame)
			cam.tracker.Motion(now, share)
			if share >= h.tuning.MotionShare {
				moved = now
				fresh := det.Heat()
				if h.chasing(cam) {
					cam.heat = addHeat(cam.heat, slices.Clone(fresh))
				}
				heat = addHeat(heat, fresh)
			}
			cam.sample.Motion = max(cam.sample.Motion, share)
		},
		OnPicture: func(n int, picture []byte) {
			h.mu.Lock()
			now := time.Now()
			if now.Sub(cam.latestAt) >= latestEvery {
				cam.latest, cam.latestAt = append(cam.latest[:0], picture...), now
			}
			// The records need one look a second, following the dog needs every one.
			often := h.attentive(cam, now) || h.chasing(cam) && now.Sub(moved) < attentiveFor
			kind, _ := cam.tracker.heard()
			due := kind != "" && now.Sub(looked) >= lookWhenHeard || now.Sub(moved) < 2*time.Second && now.Sub(looked) >= lookWhenMoving || now.Sub(looked) >= lookEvery || often
			before, blurred := cam.view()
			// Also a blurred picture shows the dog, but it cannot be compared with others.
			clear := !blurred && before == cam.turn
			due = due && (clear || h.chasing(cam) && !cam.follower.Searching())
			h.mu.Unlock()
			if !due || h.Eyes == nil {
				return
			}
			seen, err := h.Eyes.Look(picture)
			if err != nil {
				slog.Error("vision", "err", err)
				return
			}
			h.mu.Lock()
			defer h.mu.Unlock()
			h.chase(cam, n, time.Now(), seen)
			if turn, blurred := cam.view(); !clear || turn != before || blurred {
				return // the camera turns, or began to meanwhile
			}
			if now.Sub(looked) < lookWhenMoving {
				return
			}
			looked = now
			left, still := place.look(now, seen.Dogs)
			who := mover(heat, seen, left, still)
			heat = nil
			cam.tracker.Seen(now, who, len(seen.Dogs) > 0)
		},
	}
	h.mu.Lock()
	cam.reader = reader
	h.cameras[c.ID] = cam
	h.order = append(h.order, c.ID)
	if h.session != nil {
		h.join(cam, time.Now())
	}
	h.mu.Unlock()
	h.work.Add(1)
	go func() {
		defer h.work.Done()
		defer close(cam.done)
		reader.Run(ctx)
	}()
}

// Rename gives a camera another name.
func (h *Hub) Rename(id, name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.cameras[id]
	if c == nil {
		return store.ErrNotFound
	}
	session := int64(0)
	if h.session != nil {
		session = h.session.ID
	}
	if err := h.db.RenameCamera(id, name, session); err != nil {
		return err
	}
	c.Name = name
	return nil
}

// Remove stops watching a camera and deletes its rolling segments.
func (h *Hub) Remove(id string) error {
	h.mu.Lock()
	cam := h.cameras[id]
	if cam == nil {
		h.mu.Unlock()
		return store.ErrNotFound
	}
	if h.session != nil {
		h.mu.Unlock()
		return ErrRunning
	}
	delete(h.cameras, id)
	for i, o := range h.order {
		if o == id {
			h.order = append(h.order[:i:i], h.order[i+1:]...)
			break
		}
	}
	h.mu.Unlock()
	cam.cancel()
	<-cam.done
	return os.RemoveAll(h.segments(id))
}

// StartSession begins recording: the dog is alone now.
// A target makes it a training that is meant to last this long.
func (h *Hub) StartSession(target time.Duration) (store.Session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.session != nil {
		return store.Session{}, ErrRunning
	}
	now := time.Now()
	connected := false
	for _, c := range h.cameras {
		s := c.tracker.Status(now)
		connected = connected || s.Picture || s.Sound
	}
	if !connected {
		return store.Session{}, ErrNoCamera
	}
	s, err := h.db.StartSession(now, target)
	if err != nil {
		return s, err
	}
	h.session = &s
	h.told, h.news, h.sent = map[string]time.Time{}, news{}, Mood{}
	h.base, h.mood, h.closedOnes = Mood{}, Mood{}, nil
	h.started, h.reached = true, target == 0
	h.soothed, h.soothedAt = 0, time.Time{}
	h.passed = nil
	for _, c := range h.cameras {
		c.endTest()
		h.join(c, now)
	}
	h.follow(now)
	return s, nil
}

func (h *Hub) join(c *watched, now time.Time) {
	if err := h.db.SessionCamera(h.session.ID, c.Camera); err != nil {
		slog.Error("session camera", "err", err)
	}
	c.stored, c.reacted = map[*Episode]*store.Event{}, map[*Episode]bool{}
	c.counts = false
	c.sample = store.Sample{Level: -100}
	c.warned = false
	c.tracker.Restart(now)
}

// StopSession ends recording: somebody is home again.
func (h *Hub) StopSession() (store.Session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.session == nil {
		return store.Session{}, ErrNotRunning
	}
	now := time.Now()
	for _, c := range h.cameras {
		c.tracker.Finish(now)
	}
	s := *h.session
	if err := h.db.EndSession(s.ID, now); err != nil {
		return s, err
	}
	s.End = now
	h.session = nil
	if h.Follow != nil {
		h.Follow(Update{Mood: h.mood, Session: s})
	}
	if h.Notify != nil && h.wants(NoticeReport) && now.Sub(s.Start) >= reportAfter {
		h.Notify(Notice{Kind: NoticeReport, Session: s.ID})
	}
	return s, nil
}

// Mood returns what the dog is doing.
func (h *Hub) Mood() Mood {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.mood
}

// Focus is the camera on which something is happening, or "" while there is no picture.
func (h *Hub) Focus() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.focus.camera
}

// Filming tells whether a camera has delivered a picture within the last moments.
func (h *Hub) Filming(id string, within time.Duration) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.cameras[id]
	return c != nil && !c.tracker.lastPicture.IsZero() && time.Since(c.tracker.lastPicture) <= within
}

// Refresh sends the current mood again, for a display that has just been added.
func (h *Hub) Refresh() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sent = Mood{}
}

const (
	// latestEvery is how often a camera keeps a picture for people, latestFor how long it is shown.
	latestEvery = 2 * time.Second
	latestFor   = 10 * time.Second
)

// Picture is a small picture of what a camera sees now, as JPEG, or nil if it sees nothing.
func (h *Hub) Picture(id string) ([]byte, error) {
	h.mu.Lock()
	c := h.cameras[id]
	if c == nil || time.Since(c.latestAt) > latestFor {
		h.mu.Unlock()
		return nil, nil
	}
	raw := slices.Clone(c.latest)
	h.mu.Unlock()
	return vision.JPEG(raw)
}

// Reader gives access to the newest segments of a camera; nil if there is no such camera.
func (h *Hub) Reader(id string) *capture.Camera {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.cameras[id]; c != nil {
		return c.reader
	}
	return nil
}

// Snapshot returns the live status and the running session, if any.
func (h *Hub) Snapshot() ([]CameraStatus, *store.Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	list := make([]CameraStatus, 0, len(h.order))
	for _, id := range h.order {
		c := h.cameras[id]
		live := c.tracker.Status(now)
		lost := h.session != nil && c.counts && !live.Picture && !live.Sound
		list = append(list, CameraStatus{c.ID, c.Name, c.Kind, len(c.speakers) > 0, c.batteryNow(now), c.steerNow(), c.treater != nil, lost, live})
	}
	if h.session == nil {
		return list, nil
	}
	s := *h.session
	return list, &s
}

// StillPath is where a picture from the clip of an event lies, if anybody has asked for it.
func (h *Hub) StillPath(session, event int64) string {
	return filepath.Join(h.ClipDir(session), fmt.Sprintf("%d.jpg", event))
}

// ClipPath is where the clip of an event lies.
func (h *Hub) ClipPath(session, event int64) string {
	return filepath.Join(h.ClipDir(session), fmt.Sprintf("%d.mp4", event))
}

// ClipRoot holds the clips of all sessions.
func (h *Hub) ClipRoot() string { return filepath.Join(h.dir, "clips") }

// ClipDir holds the clips of a session.
func (h *Hub) ClipDir(session int64) string {
	return filepath.Join(h.ClipRoot(), fmt.Sprint(session))
}

// DeleteAll removes all sessions and clips. Cameras, people, voices and settings stay.
func (h *Hub) DeleteAll() error {
	h.mu.Lock()
	defer h.mu.Unlock() // nobody can start a session in the meantime
	if h.session != nil {
		return ErrRunning
	}
	// The folder itself stays, because it can be a disk of its own.
	list, err := os.ReadDir(h.ClipRoot())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := h.db.DeleteSessions(); err != nil {
		return err
	}
	var failed error
	for _, e := range list {
		if _, bad := strconv.ParseInt(e.Name(), 10, 64); bad != nil {
			continue // not from Doggofon
		}
		failed = errors.Join(failed, os.RemoveAll(filepath.Join(h.ClipRoot(), e.Name())))
	}
	return failed
}

func (h *Hub) segments(id string) string { return filepath.Join(h.dir, "segments", id) }

func (h *Hub) loop() {
	defer h.work.Done()
	second := time.NewTicker(time.Second)
	defer second.Stop()
	hour := time.NewTicker(time.Hour)
	defer hour.Stop()
	h.expire()
	lastSample := time.Now()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-hour.C:
			h.expire()
		case now := <-second.C:
			h.mu.Lock()
			for _, c := range h.cameras {
				c.tracker.Tick(now)
				h.checkSignal(c, now)
				h.checkBattery(c, now)
				h.searchDog(c, now)
			}
			h.follow(now)
			if h.session != nil && !h.reached && now.Sub(h.session.Start) >= h.session.Target {
				h.reached = true
				if h.Notify != nil {
					h.Notify(Notice{Kind: NoticeGoal, Session: h.session.ID})
				}
			}
			h.autoSoothe(now)
			if h.session != nil && now.Sub(lastSample) >= sampleEvery {
				lastSample = now
				h.save(now)
			}
			h.mu.Unlock()
		}
	}
}

// follow keeps the mood up to date and tells people about it during a session.
func (h *Hub) follow(now time.Time) {
	list := make([]moodInput, 0, len(h.cameras))
	for _, c := range h.cameras {
		in := moodInput{Status: c.tracker.Status(now)}
		in.Heard, in.At = c.tracker.heard()
		c.counts = c.counts || in.Picture && in.Sound
		in.Counts = c.counts
		list = append(list, in)
	}
	h.base = h.base.follow(moodOf(list), now)
	h.mood = h.rate(h.base, now)
	h.focus.choose(now, h.order, func(id string) int {
		if c := h.cameras[id]; c != nil {
			return c.tracker.interest(now)
		}
		return 0
	})
	if h.session == nil {
		return
	}
	if kind := h.news.check(h.mood, now, h.wants); kind != "" && h.Notify != nil {
		h.Notify(Notice{Kind: kind, Session: h.session.ID, Picture: h.focus.camera, Name: h.mood.Name, Calm: h.mood.Calm})
	}
	loud := sound.IsDog(h.mood.Kind) || h.mood.Kind == MoodUnknown || IsOwn(h.mood.Kind) && !h.mood.Calm
	pause := followPause
	if h.sent == h.mood {
		pause = followAgain
	} else if loud || h.sent.Kind == "" {
		pause = 0
	}
	if h.Follow != nil && now.Sub(h.sentAt) >= pause {
		h.Follow(Update{Mood: h.mood, Session: *h.session, Started: h.started, Repeat: h.sent == h.mood})
		h.sent, h.sentAt, h.started = h.mood, now, false
	}
}

// checkSignal tells people when a camera goes blind or deaf for a while, and when it is back.
func (h *Hub) checkSignal(c *watched, now time.Time) {
	if h.session == nil {
		return
	}
	var longest time.Duration
	for _, e := range c.tracker.Open() {
		if IsGap(e.Kind) {
			longest = max(longest, now.Sub(later(e.Start, h.session.Start)))
		}
	}
	if longest > 0 || c.goodSince.IsZero() {
		c.goodSince = now
	}
	limit := lostAfter
	for _, o := range h.cameras {
		if s := o.tracker.Status(now); o != c && s.Picture && s.Sound {
			limit = spareAfter
		}
	}
	switch {
	case longest > limit && !c.warned:
		c.warned = true
		h.notify(NoticeLost, c)
	case longest == 0 && c.warned && now.Sub(c.goodSince) >= backAfter:
		c.warned = false
		h.notify(NoticeBack, c)
	}
}

func (h *Hub) notify(kind string, c *watched) {
	if sound.IsDog(kind) || kind == NoticeLost {
		h.news.told = kind
	}
	if h.Notify == nil {
		return
	}
	n := Notice{Kind: kind, Camera: c.Name, Session: h.session.ID}
	if _, heard := sound.Find(kind); heard {
		n.Picture = h.focus.camera // another camera may see what this one only hears
		if c.tracker.Status(time.Now()).Picture {
			n.Picture = c.ID
		}
	}
	h.Notify(n)
}

// expire deletes old clips; those of labelled events stay.
func (h *Hub) expire() {
	if h.KeepClips <= 0 {
		return
	}
	list, err := h.db.ExpiredClips(time.Now().Add(-h.KeepClips))
	if err != nil {
		slog.Error("expired clips", "err", err)
		return
	}
	for _, e := range list {
		os.Remove(h.StillPath(e.SessionID, e.ID))
		if err := os.Remove(h.ClipPath(e.SessionID, e.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Error("expired clips", "err", err)
			continue
		}
		if err := h.db.ForgetClip(e.ID); err != nil {
			slog.Error("expired clips", "err", err)
		}
	}
}

// save stores the curves and the progress of running episodes, so a crash loses little.
func (h *Hub) save(now time.Time) {
	for _, c := range h.cameras {
		c.sample.CameraID, c.sample.At = c.ID, now
		if err := h.db.AddSample(h.session.ID, c.sample); err != nil {
			slog.Error("sample", "err", err)
		}
		c.sample = store.Sample{Level: -100}
		for _, e := range c.tracker.Open() {
			h.update(c, e)
		}
	}
	if err := h.db.Beat(h.session.ID, now); err != nil {
		slog.Error("beat", "err", err)
	}
}

func (h *Hub) update(c *watched, e *Episode) {
	ev := c.stored[e]
	if ev == nil {
		return
	}
	ev.Kind, ev.End, ev.Hits, ev.Peak, ev.Dog, ev.Seen = e.Kind, e.End, e.Hits, e.Peak, e.Dog, e.Seen
	if err := h.db.UpdateEvent(*ev); err != nil {
		slog.Error("event", "err", err)
	}
}

func (h *Hub) opened(c *watched, e *Episode) {
	if h.session == nil {
		return
	}
	start := later(e.Start, h.session.Start)
	ev := &store.Event{SessionID: h.session.ID, CameraID: c.ID, Kind: e.Kind, Start: start, End: later(e.End, start), Hits: e.Hits, Peak: e.Peak}
	if e.dog() {
		ev.Before = h.cues.before(e.Start)
	}
	id, err := h.db.AddEvent(*ev)
	if err != nil {
		slog.Error("event", "err", err)
		return
	}
	ev.ID = id
	c.stored[e] = ev
	h.react(c, e)
}

// react does what was chosen for the kind. It runs again when an episode gets its proper name.
func (h *Hub) react(c *watched, e *Episode) {
	ev := c.stored[e]
	if ev == nil || IsGap(e.Kind) {
		return
	}
	todo := h.reaction(e.Kind)
	if (todo == ReactRecord || todo == ReactNotify) && !c.reacted[e] {
		c.reacted[e] = true
		h.work.Add(1)
		go h.clip(c, e, *ev)
	}
	if todo != ReactNotify || e.Kind == KindMoving {
		return // movement is reported as a mood, over all cameras
	}
	key := e.Kind
	if e.dog() {
		key = "dog"
	}
	if last, ok := h.told[key]; ok && time.Since(last) < soundPause {
		return
	}
	h.told[key] = time.Now()
	h.notify(e.Kind, c)
}

func (h *Hub) closed(c *watched, e *Episode) {
	if h.session == nil {
		return
	}
	h.update(c, e)
	x := *e
	x.Camera = c.ID
	h.closedOnes = append(h.closedOnes, x)
	delete(c.stored, e)
	delete(c.reacted, e)
}

// clip waits until the episode is over (or long enough) and cuts the clip.
func (h *Hub) clip(c *watched, e *Episode, ev store.Event) {
	defer h.work.Done()
	end := ev.Start
	for deadline := ev.Start.Add(clipMax); time.Now().Before(deadline); {
		select {
		case <-h.ctx.Done():
			return
		case <-time.After(time.Second):
		}
		h.mu.Lock()
		running := c.stored[e] != nil
		end = e.End
		h.mu.Unlock()
		if !running {
			break
		}
	}
	h.mu.Lock()
	todo := h.reaction(e.Kind)
	unclear := e.Kind == KindMoving && !e.Dog
	h.mu.Unlock()
	if unclear {
		return // nobody would look at it
	}
	if todo != ReactRecord && todo != ReactNotify {
		return // in the meantime it is clear that it was something else, such as a person walking by
	}
	from, to := h.ClipSpan().around(ev.Start, earlier(end, ev.Start.Add(clipMax)))
	// The last segment has to be finished before it can be used.
	if wait := time.Until(to.Add(3 * time.Second)); wait > 0 {
		select {
		case <-h.ctx.Done():
			return
		case <-time.After(wait):
		}
	}
	if !h.worthClip(ev) {
		return
	}
	dir := h.ClipDir(ev.SessionID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		slog.Error("clip", "err", err)
		return
	}
	if n, err := free(dir); err == nil && n < spare {
		slog.Error("clip", "err", "the disk is almost full", "free", n)
		return
	}
	select {
	case h.cutting <- struct{}{}:
	case <-h.ctx.Done():
		return
	}
	defer func() { <-h.cutting }()
	if err := capture.Clip(h.ctx, h.ffmpeg, h.segments(c.ID), from, to, h.ClipPath(ev.SessionID, ev.ID)); err != nil {
		slog.Warn("clip", "event", ev.ID, "err", err)
		return
	}
	if err := h.db.SetClip(ev.ID); errors.Is(err, store.ErrNotFound) {
		os.RemoveAll(dir) // the session was deleted in the meantime
	} else if err != nil {
		slog.Error("clip", "err", err)
	}
}
