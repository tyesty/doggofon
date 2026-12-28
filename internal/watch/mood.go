package watch

import "time"

// Moods besides the sound groups: what the dog is doing, over all cameras.
const (
	MoodResting = "resting"
	MoodAsleep  = "asleep"
	MoodMoving  = KindMoving
	MoodUnknown = "unknown"
)

const (
	// asleepAfter is how long it stays calm before the dog is probably asleep.
	asleepAfter = 15 * time.Minute
	// restingAfter is how long it is calm before people are told that things have settled.
	restingAfter = time.Minute
	// movingAfter leaves out getting up and lying down again.
	movingAfter = 5 * time.Second
	// movingPause keeps a restless dog from becoming a flood of messages.
	movingPause = 10 * time.Minute
)

// Mood is what the dog is doing and since when.
type Mood struct {
	Kind  string
	Since time.Time
	// Name is what people called the state, if it is one of their own.
	Name string
	// Calm is set when people regard it as calm.
	Calm bool
}

// moodInput is what one camera contributes.
type moodInput struct {
	Status
	// Heard and At are the latest dog sound that is still going on.
	Heard string
	At    time.Time
	// Counts is set once the camera has delivered picture and sound. A camera that is switched
	// off all the time makes nothing unknown, one that goes blind does.
	Counts bool
}

// moodOf reduces all cameras to one kind. Without full signal it is never calm.
func moodOf(list []moodInput) string {
	var loudest string
	var at time.Time
	moving, full, missing := false, false, false
	for _, c := range list {
		if c.Heard != "" && c.At.After(at) {
			loudest, at = c.Heard, c.At
		}
		moving = moving || c.Activity == ActivityMoving
		if c.Picture && c.Sound {
			full = true
		} else if c.Counts {
			missing = true
		}
	}
	switch {
	case loudest != "":
		return loudest
	case moving:
		return MoodMoving
	case missing || !full:
		return MoodUnknown
	}
	return MoodResting
}

// follow returns the mood after kind was seen at now. Falling asleep keeps the time since when
// it has been calm.
func (m Mood) follow(kind string, now time.Time) Mood {
	if m.Kind == MoodAsleep && kind == MoodResting {
		return m
	}
	if m.Kind != kind {
		return Mood{Kind: kind, Since: now}
	}
	if kind == MoodResting && now.Sub(m.Since) >= asleepAfter {
		m.Kind = MoodAsleep
	}
	return m
}

// news decides which changes of the mood are worth a message. Sounds are reported on their own.
type news struct {
	told  string
	moved time.Time
	// own is what people last heard about each of their own states.
	own map[string]toldState
}

// toldState is when a state had begun that people heard about, and when they did.
type toldState struct{ since, at time.Time }

func (n *news) check(m Mood, now time.Time, wants func(kind string) bool) string {
	tell := false
	switch lasted := now.Sub(m.Since); m.Kind {
	case MoodMoving:
		tell = lasted >= movingAfter && now.Sub(n.moved) >= movingPause
	case MoodResting:
		// Only when people last heard something else.
		tell = lasted >= restingAfter && n.told != "" && n.told != MoodAsleep
	case MoodAsleep:
		tell = true
	default:
		// Once each time it applies, whatever people heard in between.
		last, ok := n.own[m.Kind]
		tell = IsOwn(m.Kind) && (!ok || !last.since.Equal(m.Since) && now.Sub(last.at) >= movingPause)
	}
	if !tell || n.told == m.Kind && !IsOwn(m.Kind) || !wants(m.Kind) {
		return ""
	}
	n.told = m.Kind
	if IsOwn(m.Kind) {
		if n.own == nil {
			n.own = map[string]toldState{}
		}
		n.own[m.Kind] = toldState{m.Since, now}
	}
	if m.Kind == MoodMoving {
		n.moved = now
	}
	return m.Kind
}
