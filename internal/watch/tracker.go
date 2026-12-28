// Package watch turns raw measurements into episodes ("barked from … to …") and a live status.
package watch

import (
	"sort"
	"time"

	"github.com/tyesty/doggofon/internal/sound"
)

// Episode kinds besides the sound groups.
const (
	KindMoving = "moving"
	// KindStir is movement that is certainly not the dog's.
	KindStir = "stir"
	// KindTurn is the dog moving where it lies: it turns over, scratches itself, lifts its
	// head or sniffs at something.
	KindTurn = "turn"
	// KindVoice is a recording that Doggofon played to the dog.
	KindVoice = "voice"
	// KindNoPicture and KindNoSound are gaps: Doggofon cannot say what happened.
	KindNoPicture = "no_picture"
	KindNoSound   = "no_sound"
)

// IsGap tells whether the kind means "we do not know".
func IsGap(kind string) bool { return kind == KindNoPicture || kind == KindNoSound }

// Activity values of the live status.
const (
	ActivityUnknown = "unknown"
	ActivityResting = "resting"
	// ActivityMoving is the dog on its feet. Movement in which it was not recognised stays in the
	// records, but nobody is told: a lifted head is not worth it, and a dog that walks around is
	// soon recognised by one of the cameras.
	ActivityMoving = "moving"
)

// Tuning holds the times and limits of the tracker.
type Tuning struct {
	// SoundGap closes a sound episode after this much silence.
	SoundGap time.Duration
	// MotionShare is the share of changed pixels that counts as movement.
	MotionShare float64
	// MotionHits of the last MotionSpan readings must show movement to open an episode.
	MotionHits, MotionSpan int
	// RestAfter closes a movement episode after this long without movement.
	RestAfter time.Duration
	// Lost is how long a stream may stay without data.
	Lost time.Duration
	// Mute is how long pure digital silence may last before the microphone counts as off.
	Mute time.Duration
	// Faint is the loudness (dBFS) below which a dog sound only counts when another one follows
	// within FaintPair: rustling next to the microphone sounds like a dog now and then.
	Faint     float64
	FaintPair time.Duration
}

// DefaultTuning is a starting point; to be adjusted with recordings of the real room.
func DefaultTuning() Tuning {
	return Tuning{
		SoundGap: 12 * time.Second, MotionShare: 0.004, MotionHits: 4, MotionSpan: 8,
		RestAfter: 15 * time.Second, Lost: 8 * time.Second, Mute: 20 * time.Second,
		Faint: -45, FaintPair: 5 * time.Second,
	}
}

// Episode is something that lasted for a while.
type Episode struct {
	Kind       string
	Start, End time.Time
	// Hits counts the measurements that showed it.
	Hits int
	// Peak is the highest loudness (dBFS) of sounds or the highest motion share.
	Peak float64
	// other marks a sound that is not the dog's.
	other bool
	// vague marks an episode without a proper name yet.
	vague bool
	// Camera is only set where the episodes of several cameras come together.
	Camera string
	// Dog is set once the dog was recognised in the movement; strange counts the pictures in
	// which somebody else moved.
	Dog     bool
	strange int
	// looks counts all pictures that were looked at meanwhile, turns those in which it stayed lying.
	looks, turns int
	// Seen counts the pictures from that time with the dog in it, no matter whether it moved.
	Seen int
}

// Mover is who moves in a picture.
type Mover int

const (
	MoverUnclear Mover = iota
	MoverDog
	MoverOther
	// MoverTurn is the dog that stays where it lies.
	MoverTurn
)

const (
	// moverFor is how long the last clear answer holds while the next ones are unclear.
	moverFor = 10 * time.Second
	// strangeEnough pictures with somebody else turn a movement into one that is not the dog's.
	strangeEnough = 2
	// dogFor is how long the dog counts as being in the picture after it was seen.
	dogFor = 45 * time.Second
	// seenBefore is how long before a sound the dog may have been seen and still counts as in
	// the picture.
	seenBefore = 3 * time.Second
)

// dog tells whether the episode is a sound of the dog.
func (e *Episode) dog() bool { return !e.other && e.Kind != KindMoving && !IsGap(e.Kind) }

// Status is the live view of one camera.
type Status struct {
	Picture  bool   `json:"picture"`
	Sound    bool   `json:"sound"`
	Activity string `json:"activity"`
	// Dog tells whether the dog was recognised lately.
	Dog   bool   `json:"dog"`
	Heard string `json:"heard"`
	// Others are the other sounds that somebody chose to be watched.
	Others []string `json:"others"`
	Level  float64  `json:"level"`
	Motion float64  `json:"motion"`
}

// Tracker follows one camera. The caller supplies the time and serialises the calls.
type Tracker struct {
	tuning Tuning
	// OnOpen and OnClose report episodes; the pointer stays the same for one episode.
	OnOpen, OnClose func(*Episode)
	// OnName reports that a vague episode got its proper kind.
	OnName func(*Episode)

	open                             map[string]*Episode
	lastPicture, lastAudio, lastLoud time.Time
	recent                           []bool
	level, motion                    float64
	mover                            Mover
	moverAt, dogAt                   time.Time
	faint                            faint
}

// faint is a very quiet dog sound that waits for a second one.
type faint struct {
	at    time.Time
	level float64
}

// NewTracker starts without any signal.
func NewTracker(t Tuning) *Tracker {
	return &Tracker{tuning: t, open: map[string]*Episode{}, level: -100}
}

// Restart forgets open episodes, so a new session only contains what happens from now on.
func (t *Tracker) Restart(now time.Time) {
	t.open = map[string]*Episode{}
	t.recent = nil
	t.mover = MoverUnclear
	t.faint = faint{}
	t.Tick(now)
}

// Sound takes one classified window.
func (t *Tracker) Sound(now time.Time, r sound.Result) {
	t.lastAudio = now
	t.level = r.Level
	if r.Level > -99 {
		t.lastLoud = now
	}
	if r.Heard != "" && t.sure(now, r) {
		kind := t.settle(r)
		known := t.open[kind] != nil
		if f := t.faint; !known && !f.at.IsZero() {
			t.hit(f.at, kind, f.level) // it began with the first one
		}
		t.faint = faint{}
		t.hit(now, kind, r.Level)
		if !known {
			t.open[kind].vague = r.Vague
		}
	}
	for _, kind := range r.Others {
		t.hit(now, kind, r.Level)
	}
	t.Tick(now)
}

// sure tells whether a dog sound counts: at once when it is loud enough or goes on, otherwise
// when it is the second one in a short time.
func (t *Tracker) sure(now time.Time, r sound.Result) bool {
	if now.Sub(t.faint.at) > t.tuning.FaintPair {
		t.faint = faint{}
	}
	if r.Level >= t.tuning.Faint || !t.faint.at.IsZero() {
		return true
	}
	for _, e := range t.open {
		if e.dog() {
			return true
		}
	}
	t.faint = faint{now, r.Level}
	return false
}

// settle keeps one bout of barking one episode, although single windows may only be
// recognised as "some dog sound": those join a named episode, and a vague episode takes on
// the first name that follows.
func (t *Tracker) settle(r sound.Result) string {
	for kind, e := range t.open {
		if !e.dog() || kind == r.Heard {
			continue
		}
		if r.Vague {
			return kind
		}
		if e.vague && t.open[r.Heard] == nil {
			delete(t.open, kind)
			e.Kind, e.vague = r.Heard, false
			t.open[e.Kind] = e
			if t.OnName != nil {
				t.OnName(e)
			}
			break
		}
	}
	return r.Heard
}

// Seen takes who moves according to a picture, and whether the dog is in it.
func (t *Tracker) Seen(now time.Time, who Mover, dog bool) {
	if dog {
		t.dogAt = now
		for _, e := range t.open {
			e.Seen++
		}
	}
	e := t.open[KindMoving]
	if e != nil {
		e.looks++
	}
	if who == MoverUnclear {
		return
	}
	t.mover, t.moverAt = who, now
	switch {
	case e == nil:
	case who == MoverDog:
		e.Dog, e.strange = true, 0
	case e.Dog:
	case who == MoverTurn:
		// Not when most of it was unclear: it may have been on its feet.
		if e.turns++; e.turns*2 > e.looks {
			t.rename(e, KindTurn)
		}
	default:
		if e.strange++; e.strange >= strangeEnough {
			t.rename(e, KindStir)
		}
	}
}

// rename makes a movement one of another kind, unless one of those is going on already. Then the
// older one goes on and this one runs out.
func (t *Tracker) rename(e *Episode, kind string) {
	if t.open[kind] != nil {
		return
	}
	delete(t.open, KindMoving)
	e.Kind, e.other = kind, true
	t.open[kind] = e
	if t.OnName != nil {
		t.OnName(e)
	}
}

// moving is the kind of episode that movement belongs to right now.
func (t *Tracker) moving(now time.Time) string {
	if now.Sub(t.moverAt) > moverFor {
		return KindMoving
	}
	e := t.open[KindMoving]
	switch {
	case t.mover == MoverOther && (t.open[KindStir] != nil || e != nil && e.Dog):
		return KindStir
	case t.mover == MoverTurn && (e == nil || e.Dog):
		return KindTurn
	}
	return KindMoving
}

// Motion takes the share of changed pixels of one frame.
func (t *Tracker) Motion(now time.Time, share float64) {
	t.lastPicture = now
	t.motion = share
	moved := share >= t.tuning.MotionShare
	t.recent = append(t.recent, moved)
	if len(t.recent) > t.tuning.MotionSpan {
		t.recent = t.recent[1:]
	}
	hits := 0
	for _, m := range t.recent {
		if m {
			hits++
		}
	}
	// A single twitch neither opens an episode nor keeps one open.
	if moved && hits >= t.tuning.MotionHits {
		kind := t.moving(now)
		t.hit(now, kind, share)
		if kind == KindMoving && t.mover == MoverDog && now.Sub(t.moverAt) <= moverFor {
			t.open[kind].Dog = true
		}
	}
	t.Tick(now)
}

// Blur takes a frame that says nothing because the camera itself turns. The picture is there, and
// a movement that was going on neither ends nor gets stronger.
func (t *Tracker) Blur(now time.Time) {
	t.lastPicture = now
	t.motion = 0
	for _, kind := range []string{KindMoving, KindStir, KindTurn} {
		if e := t.open[kind]; e != nil {
			e.End = now
		}
	}
	t.Tick(now)
}

// Tick closes what is over and notices lost streams. Call it at least once a second.
func (t *Tracker) Tick(now time.Time) {
	t.gap(now, KindNoPicture, !t.hasPicture(now), t.lastPicture)

	t.gap(now, KindNoSound, !t.hasSound(now), t.lastLoud)
	for kind, e := range t.open {
		if IsGap(kind) {
			continue
		}
		limit := t.tuning.SoundGap
		if kind == KindMoving || kind == KindStir || kind == KindTurn {
			limit = t.tuning.RestAfter
		}
		if now.Sub(e.End) > limit {
			t.close(e)
		}
	}
}

// Finish closes everything, for the end of a session.
func (t *Tracker) Finish(now time.Time) {
	for _, e := range t.Open() {
		if IsGap(e.Kind) {
			e.End = now
		}
		t.close(e)
	}
}

// Open returns the running episodes, oldest first.
func (t *Tracker) Open() []*Episode {
	list := make([]*Episode, 0, len(t.open))
	for _, e := range t.open {
		list = append(list, e)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Start.Before(list[j].Start) })
	return list
}

// Status describes the moment.
func (t *Tracker) Status(now time.Time) Status {
	s := Status{Picture: t.hasPicture(now), Sound: t.hasSound(now), Activity: ActivityUnknown, Others: []string{}, Level: -100}
	if s.Picture {
		s.Motion = t.motion
		s.Activity = ActivityResting
		s.Dog = !t.dogAt.IsZero() && now.Sub(t.dogAt) <= dogFor
		if e := t.open[KindMoving]; e != nil && e.Dog {
			s.Activity = ActivityMoving
		}
	}
	if s.Sound {
		s.Level = t.level
	}
	s.Heard, _ = t.heard()
	for _, e := range t.Open() {
		if e.other {
			s.Others = append(s.Others, e.Kind)
		}
	}
	return s
}

// heard is the latest dog sound that is still going on.
func (t *Tracker) heard() (kind string, at time.Time) {
	for _, e := range t.open {
		if e.dog() && e.End.After(at) {
			kind, at = e.Kind, e.End
		}
	}
	return kind, at
}

func (t *Tracker) hasPicture(now time.Time) bool {
	return !t.lastPicture.IsZero() && now.Sub(t.lastPicture) <= t.tuning.Lost
}

func (t *Tracker) hasSound(now time.Time) bool {
	return !t.lastAudio.IsZero() && now.Sub(t.lastAudio) <= t.tuning.Lost &&
		!t.lastLoud.IsZero() && now.Sub(t.lastLoud) <= t.tuning.Mute
}

func (t *Tracker) hit(now time.Time, kind string, value float64) {
	e := t.open[kind]
	if e == nil {
		e = &Episode{Kind: kind, Start: now, Peak: value, other: kind != KindMoving && !sound.IsDog(kind)}
		if !t.dogAt.IsZero() && now.Sub(t.dogAt) <= seenBefore {
			e.Seen = 1
		}
		t.open[kind] = e
		if t.OnOpen != nil {
			t.OnOpen(e)
		}
	}
	e.End = now
	e.Hits++
	e.Peak = max(e.Peak, value)
}

// gap opens or closes a gap episode. It reaches back to the last good data;
// the store cuts it at the start of the session.
func (t *Tracker) gap(now time.Time, kind string, missing bool, since time.Time) {
	e := t.open[kind]
	switch {
	case missing && e == nil:
		start := now
		if !since.IsZero() && now.Sub(since) < time.Minute {
			start = since
		}
		e = &Episode{Kind: kind, Start: start, End: now}
		t.open[kind] = e
		if t.OnOpen != nil {
			t.OnOpen(e)
		}
	case missing:
		e.End = now
	case e != nil:
		e.End = now
		t.close(e)
	}
}

func (t *Tracker) close(e *Episode) {
	delete(t.open, e.Kind)
	if t.OnClose != nil {
		t.OnClose(e)
	}
}
