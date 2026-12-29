package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/tyesty/doggofon/internal/push"
	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/store"
	"github.com/tyesty/doggofon/internal/text"
	"github.com/tyesty/doggofon/internal/watch"
)

// activityKind marks the tokens of Live Activities: on its own it starts one, followed by
// ":<session>" it reaches the one that shows this session.
const activityKind = "activity"

// Notifier sends notices to every registered iPhone and keeps the Live Activities up to date.
type Notifier struct {
	signer  push.Signer
	client  *push.Client
	db      *store.Store
	notices chan watch.Notice
	updates chan watch.Update
	// Skip leaves out devices by their sign-in, for example those that film; nil leaves out none.
	Skip func(signin string) bool
	// Picture takes a picture with a camera; nil sends notifications without.
	Picture func(camera string) ([]byte, error)

	mu       sync.Mutex
	sent     time.Time // when Apple last took a notification
	pictures []kept
}

// kept is the picture of a notification. Apple only gets to see the ID; the devices fetch the
// picture from here.
type kept struct {
	id  string
	raw []byte
}

// keepPictures is enough for everything a phone may want to show again; a picture has about 30 KB.
const keepPictures = 50

// NewNotifier prepares sending; without a signer nothing is sent.
func NewNotifier(signer push.Signer, db *store.Store) *Notifier {
	return &Notifier{signer: signer, client: push.New(), db: db, notices: make(chan watch.Notice, 32), updates: make(chan watch.Update, 32)}
}

// Notify queues a notice and never blocks.
func (n *Notifier) Notify(v watch.Notice) {
	select {
	case n.notices <- v:
	default:
		slog.Warn("notification dropped", "kind", v.Kind)
	}
}

// Follow queues an update for the Live Activities and never blocks.
func (n *Notifier) Follow(v watch.Update) {
	select {
	case n.updates <- v:
	default:
		slog.Warn("live activity update dropped", "mood", v.Kind)
	}
}

// Run sends until the context ends. The two kinds never wait for each other.
func (n *Notifier) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case v := <-n.notices:
				picture := n.take(v.Picture)
				word := func(lang string) push.Message { return illustrate(notice(v, lang), picture, v.Picture) }
				if v.Kind == watch.NoticeReport || v.Kind == watch.NoticeGoal {
					s, events, err := load(n.db, v.Session)
					if err != nil {
						slog.Error("report", "err", err)
						continue
					}
					word = func(lang string) push.Message { return reportNotice(n.db, v, lang, s, events) }
				}
				n.send(ctx, "", func(d store.Device) push.Message { return word(d.Lang) })
			}
		}
	})
	wg.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case v := <-n.updates:
				n.follow(ctx, v)
			}
		}
	})
	wg.Wait()
}

// take keeps what a camera sees at this moment and returns the ID of the picture, "" without one.
func (n *Notifier) take(camera string) string {
	if camera == "" || n.Picture == nil || n.signer == nil {
		return ""
	}
	raw, err := n.Picture(camera)
	if err != nil {
		slog.Error("picture of a notification", "err", err)
	}
	if raw == nil {
		return ""
	}
	id := rand.Text()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pictures = append(n.pictures, kept{id, raw})
	if len(n.pictures) > keepPictures {
		n.pictures = slices.Delete(n.pictures, 0, 1)
	}
	return id
}

// illustrate tells the app where to get the picture before it shows the notification.
func illustrate(m push.Message, picture, camera string) push.Message {
	if picture == "" {
		return m
	}
	p := m.Payload.(map[string]any)
	p["picture"], p["camera"] = picture, camera
	aps := p["aps"].(map[string]any)
	aps["mutable-content"], aps["category"] = 1, "picture"
	return m
}

// noticePicture answers with the picture of a notification, as long as it is kept.
func (s *Server) noticePicture(w http.ResponseWriter, r *http.Request) {
	if n := s.opt.Notifier; n != nil {
		n.mu.Lock()
		i := slices.IndexFunc(n.pictures, func(k kept) bool { return k.id == r.PathValue("id") })
		var raw []byte
		if i >= 0 {
			raw = n.pictures[i].raw
		}
		n.mu.Unlock()
		if raw != nil {
			w.Header().Set("Cache-Control", "private, max-age=86400")
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(raw)
			return
		}
	}
	fail(w, http.StatusNotFound, "not_found")
}

// notice words a notification in the language of the phone. Only what needs somebody makes a
// sound; good news and changes of the mood arrive quietly.
func notice(v watch.Notice, lang string) push.Message {
	body := ""
	switch {
	case v.Kind == watch.NoticeBattery:
		body = text.Get(lang, "push.batteryText", v.Camera, v.Level)
	case v.Camera != "":
		body = text.Get(lang, "push.camera", v.Camera)
	case v.Kind == watch.MoodAsleep:
		body = text.Get(lang, "push.asleepText")
	}
	title := v.Name
	if title == "" {
		title = text.Push(lang, v.Kind)
	}
	alert := map[string]any{"title": title}
	if body != "" {
		alert["body"] = body
	}
	aps := map[string]any{"alert": alert, "thread-id": "session"}
	m := push.Message{Kind: "alert"}
	g, heard := sound.Find(v.Kind)
	switch {
	case g.Dog || g.Urgent || v.Kind == watch.NoticeLost || v.Kind == watch.NoticeBattery:
		aps["sound"], aps["interruption-level"] = "default", "time-sensitive"
		if g.Dog {
			// One message that is always up to date instead of a pile of the same ones.
			m.Collapse = "dog"
		}
	case heard:
		aps["sound"] = "default"
	case v.Name != "" && !v.Calm:
		aps["sound"], aps["interruption-level"] = "default", "time-sensitive"
		m.Collapse = "mood"
	case v.Kind != watch.NoticeBack:
		// The latest mood replaces the one before.
		m.Collapse = "mood"
	}
	m.Payload = map[string]any{"aps": aps, "session": v.Session}
	return m
}

func (n *Notifier) follow(ctx context.Context, v watch.Update) {
	own := fmt.Sprintf("%s:%d", activityKind, v.Session.ID)
	if v.Started {
		n.send(ctx, activityKind, func(d store.Device) push.Message { return activity(v, "start", d.Lang) })
		return
	}
	event := "update"
	if !v.Session.End.IsZero() {
		event = "end"
	}
	n.send(ctx, own, func(d store.Device) push.Message { return activity(v, event, d.Lang) })
	if event == "end" {
		if err := n.db.ForgetKind(own); err != nil {
			slog.Error("live activity", "err", err)
		}
	}
}

// activity is a push for a Live Activity; the names match DoggofonAttributes in the app.
func activity(v watch.Update, event, lang string) push.Message {
	now := time.Now()
	state := map[string]any{"text": moodText(lang, v.Mood), "tone": moodTone(v.Mood), "since": unix(v.Since), "end": 0}
	aps := map[string]any{"timestamp": now.Unix(), "event": event, "content-state": state, "stale-date": now.Add(watch.FollowStale).Unix()}
	switch event {
	case "start":
		// Asks iOS to wake the app, so that it registers the token for the updates.
		aps["input-push-token"] = 1
		aps["attributes-type"] = "DoggofonAttributes"
		aps["attributes"] = map[string]any{"session": v.Session.ID, "start": unix(v.Session.Start)}
		aps["alert"] = map[string]any{"title": text.Get(lang, "alone"), "body": moodText(lang, v.Mood)}
	case "end":
		state["text"], state["tone"], state["end"] = text.Get(lang, "over"), "calm", unix(v.Session.End)
		delete(aps, "stale-date")
		aps["dismissal-date"] = now.Add(5 * time.Minute).Unix()
	}
	m := push.Message{Kind: "liveactivity", Payload: map[string]any{"aps": aps}}
	if v.Repeat {
		m.Priority = 5 // does not use up the allowance for urgent updates
	}
	return m
}

func unix(t time.Time) float64 { return float64(t.UnixMilli()) / 1000 }

// send delivers a message to all tokens of a kind.
func (n *Notifier) send(ctx context.Context, kind string, word func(store.Device) push.Message) {
	if n.signer == nil {
		return
	}
	devices, err := n.db.Devices(kind)
	if err != nil {
		slog.Error("devices", "err", err)
		return
	}
	for _, d := range devices {
		// A Live Activity that is already there goes on, or it would show something outdated.
		if (kind == "" || kind == activityKind) && n.Skip != nil && n.Skip(d.Signin) {
			continue
		}
		_ = n.deliver(ctx, d, word(d))
	}
}

// tellAdmins sends something that concerns the server itself.
func (n *Notifier) tellAdmins(ctx context.Context, word func(lang string) push.Message) {
	devices, err := n.db.Devices("")
	if err != nil {
		slog.Error("devices", "err", err)
		return
	}
	for _, d := range devices {
		if d.Admin {
			_ = n.deliver(ctx, d, word(d.Lang))
		}
	}
}

// deliver hands one message to Apple and forgets devices that no longer exist.
func (n *Notifier) deliver(ctx context.Context, d store.Device, m push.Message) error {
	m.Token, m.Sandbox = d.Token, d.Sandbox
	var err error
	for try := range 3 {
		if try > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		err = n.client.Send(ctx, n.signer, m)
		if err == nil {
			n.mu.Lock()
			n.sent = time.Now()
			n.mu.Unlock()
			return nil
		}
		if errors.Is(err, push.ErrOff) || ctx.Err() != nil {
			return err
		}
		if errors.Is(err, push.ErrGone) {
			slog.Info("push token expired", "kind", d.Kind)
			_ = n.db.DeleteDevice(d.Token)
			return err
		}
		slog.Error("push", "kind", m.Kind, "try", try+1, "err", err)
	}
	return err
}
