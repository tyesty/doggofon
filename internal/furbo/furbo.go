// Package furbo is the driver for Furbo treat cameras. They have no open interface: Doggofon signs in
// at Furbo to get the key of the camera and then fetches picture and sound from it directly in the
// home network. The maker's library does that in a locked process of its own, see link/link.c.
package furbo

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
)

// Driver knows the Furbo 2. Other models speak a different protocol.
type Driver struct {
	// Link is the command that talks to the camera; without one no Furbo can be added.
	Link []string
	// Save keeps a renewed sign-in.
	Save func(id string, c camera.Config) error

	cloud cloud
	mu    sync.Mutex
	// waiting are sign-ins that wait for the code from the mail, by e-mail address.
	waiting map[string]pending
	// renewed holds the newest configuration by camera, blocked until when not to sign in again.
	renewed map[string]camera.Config
	blocked map[string]time.Time
	// absent are cameras that could not be reached just now. go2rtc asks again at once, and every
	// attempt asks Furbo as well.
	absent map[string]absence
	// links are the running connections by camera.
	links map[string]*link
	// silence ends a connection on which nothing comes any more.
	silence time.Duration
	// answer is how long the camera may take to confirm a treat.
	answer time.Duration
}

// link is a running connection to a camera.
type link struct {
	orders io.Writer
	// treat lets one treat pass at a time, treated is the camera's answer to it.
	treat   sync.Mutex
	treated chan bool
}

// absentFor is how long Doggofon waits before it tries to reach a camera again.
const absentFor = 10 * time.Second

type absence struct {
	until time.Time
	err   error
}

type pending struct {
	password, client, candidate string
	until                       time.Time
}

// models are the ones that need only the account and the token of the camera.
var models = []string{"FB002"}

// New prepares the driver.
// New leaves the driver out of the choice of cameras unless both the link and the keys are there.
func New(program []string, keys Keys) *Driver {
	if !keys.complete() {
		program = nil
	}
	return &Driver{Link: program, cloud: cloud{keys, cloudURL, &http.Client{}}, waiting: map[string]pending{},
		renewed: map[string]camera.Config{}, blocked: map[string]time.Time{}, absent: map[string]absence{}, links: map[string]*link{}, silence: 25 * time.Second, answer: 5 * time.Second}
}

func (d *Driver) Info() camera.Info {
	return camera.Info{Kind: "furbo", Icon: camera.IconCamera, Hidden: len(d.Link) == 0, Fields: []camera.Field{
		{Key: "email", Type: camera.Text, Placeholder: "name@example.com", Help: true},
		{Key: "password", Type: camera.Secret, Help: true},
		{Key: "code", Type: camera.Text, Later: true, Help: true},
	}}
}

// Check signs in. The first time Furbo sends a code by mail, for which Doggofon then asks.
func (d *Driver) Check(ctx context.Context, c camera.Config) (camera.Config, error) {
	email, code := strings.ToLower(strings.TrimSpace(c["email"])), strings.TrimSpace(c["code"])
	if !strings.Contains(email, "@") || strings.ContainsAny(email, " \r\n\t") {
		return nil, camera.Invalid("bad_email")
	}
	if c["password"] == "" {
		return nil, camera.Invalid("furbo_refused")
	}
	d.mu.Lock()
	p, known := d.waiting[email]
	d.mu.Unlock()
	if code == "" || !known || time.Now().After(p.until) {
		return d.begin(ctx, email, c["password"])
	}
	proof, err := d.cloud.verify(ctx, p.candidate, code)
	if isCode(err, codeExpired) {
		d.forget(email)
	}
	if err != nil {
		return nil, explain(err)
	}
	d.forget(email)
	s, candidate, err := d.cloud.login(ctx, email, p.password, p.client, proof)
	if err == nil && candidate != "" {
		err = errors.New("furbo wants another code")
	}
	if err != nil {
		return nil, explain(err)
	}
	if s.Proof == "" {
		s.Proof = proof
	}
	return d.finish(ctx, email, p.password, p.client, s)
}

func (d *Driver) begin(ctx context.Context, email, password string) (camera.Config, error) {
	hidden, err := d.cloud.keys.encrypt(password)
	if err != nil {
		return nil, camera.Invalid("furbo_refused") // longer than any password can be
	}
	client := newID()
	s, candidate, err := d.cloud.login(ctx, email, hidden, client, "")
	if err != nil {
		return nil, explain(err)
	}
	if candidate == "" {
		return d.finish(ctx, email, hidden, client, s)
	}
	if candidate, err = d.cloud.sendCode(ctx, candidate); err != nil {
		return nil, explain(err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	maps.DeleteFunc(d.waiting, func(_ string, p pending) bool { return time.Now().After(p.until) })
	d.waiting[email] = pending{hidden, client, candidate, time.Now().Add(10 * time.Minute)}
	return nil, camera.Ask("code")
}

func (d *Driver) forget(email string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.waiting, email)
}

func (d *Driver) finish(ctx context.Context, email, password, client string, s signin) (camera.Config, error) {
	list, err := d.cloud.devices(ctx, s.Account, s.Token)
	if err != nil {
		return nil, explain(err)
	}
	i := slices.IndexFunc(list, func(v device) bool { return slices.Contains(models, v.Model) && v.UID != "" })
	if i < 0 {
		return nil, camera.Invalid("furbo_model")
	}
	return camera.Config{"email": email, "secret": password, "client": client, "proof": s.Proof,
		"account": s.Account, "token": s.Token, "device": list[i].ID}, nil
}

// explain turns a refusal into something the person can act on.
func explain(err error) error {
	slog.Info("furbo sign-in", "err", err)
	switch {
	case isCode(err, codeSignIn):
		return camera.Invalid("furbo_refused")
	case isCode(err, codeWrong):
		return camera.Invalid("bad_code")
	case isCode(err, codeExpired):
		return camera.Invalid("old_code")
	case isCode(err, codeTooMany, codeRateLimited):
		return camera.Invalid("furbo_too_many")
	}
	return camera.Invalid("furbo_unreachable")
}

// Source says that this driver fetches the picture itself.
func (d *Driver) Source(c camera.Config) (camera.Source, error) {
	if c["device"] == "" {
		return camera.Source{}, camera.Invalid("furbo_model")
	}
	return camera.Source{Own: true}, nil
}

// Stream passes picture and sound on until the context ends or the camera is gone.
func (d *Driver) Stream(ctx context.Context, c camera.Camera, w io.Writer) error {
	if len(d.Link) == 0 {
		return errors.New("furbo: the program that talks to the camera is missing")
	}
	d.mu.Lock()
	gone := d.absent[c.ID]
	d.mu.Unlock()
	if time.Now().Before(gone.until) {
		return gone.err
	}
	dev, account, err := d.key(ctx, c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	cmd := exec.CommandContext(ctx, d.Link[0], d.Link[1:]...)
	// It gets nothing but the key of the library and the one of this camera.
	cmd.Env = []string{}
	orders, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	l := &link{orders: orders, treated: make(chan bool, 1)}
	var said tail
	cmd.Stderr = &said
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer orders.Close()
	if _, err := io.WriteString(orders, strings.Join([]string{d.cloud.keys.Library, dev.UID, account, dev.Access, dev.DeviceToken}, "\n")+"\n"); err != nil {
		return err
	}
	defer func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.links[c.ID] == l {
			delete(d.links, c.ID)
		}
	}()
	watch := time.AfterFunc(d.silence, func() { cancel(errors.New("nothing comes any more")) })
	defer watch.Stop()
	showed := false
	err = relay(out, w, func(first bool) {
		watch.Reset(d.silence)
		if first {
			showed = true
			d.mu.Lock()
			defer d.mu.Unlock()
			d.links[c.ID] = l
		}
	}, l.treated)
	why := context.Cause(ctx)
	cancel(nil)
	_ = cmd.Wait()
	if why != nil {
		return fmt.Errorf("furbo: %w, %s", why, said.reason())
	}
	err = fmt.Errorf("furbo: %w, %s", err, said.reason())
	if !showed {
		d.mu.Lock()
		d.absent[c.ID] = absence{time.Now().Add(absentFor), err}
		d.mu.Unlock()
	}
	return err
}

// Treat throws one treat over the running connection. It is sent once and never again: two treats
// for one press would be worse than none.
func (d *Driver) Treat(ctx context.Context, c camera.Camera) error {
	d.mu.Lock()
	l := d.links[c.ID]
	d.mu.Unlock()
	if l == nil {
		return camera.Invalid("camera_unreachable")
	}
	l.treat.Lock()
	defer l.treat.Unlock()
	select {
	case <-l.treated: // a late answer to the one before
	default:
	}
	if _, err := io.WriteString(l.orders, "t"); err != nil {
		return camera.Invalid("camera_unreachable")
	}
	select {
	case ok := <-l.treated:
		if !ok {
			return camera.ErrRefused
		}
		return nil
	case <-time.After(d.answer):
	case <-ctx.Done():
	}
	return camera.ErrUnsure
}

const (
	frameMax = 2 << 20
	// heldMax is how much is kept while waiting for the start.
	heldMax = 16 << 20
	// aacMS is how long one piece of sound is: 1024 samples at 16 kHz.
	aacMS = 64
	// drift is how far sound may be from its arrival before the clock is set again.
	drift = 300
	// startMS is how long the start waits for sound; a camera may have none.
	startMS = 5000
)

// relay turns the frames of the link into a stream. The camera gives no usable time, so the
// arrival counts. Sound arrives in bursts and is spread evenly.
func relay(from io.Reader, w io.Writer, alive func(first bool), treated chan<- bool) error {
	r, m := bufio.NewReaderSize(from, 1<<18), newMuxer(w)
	var head [13]byte
	var origin, sound int64 = -1, -1
	// go2rtc decides within its first seconds which tracks there are and drops the others for good.
	// After an unclean end the camera sends sound long before the picture moves, so the start is
	// held back until both are flowing.
	type piece struct {
		video bool
		data  []byte
		ms    int64
	}
	var held []piece
	var pictures, sounds, waiting int
	seen, started := false, false
	for {
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return err
		}
		at, size := int64(binary.BigEndian.Uint64(head[1:])), binary.BigEndian.Uint32(head[9:])
		if size > frameMax || !strings.ContainsRune("VAT", rune(head[0])) {
			return errors.New("unexpected data")
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return err
		}
		if head[0] == 'T' {
			select {
			case treated <- len(data) == 1 && data[0] == 0:
			default:
			}
			continue
		}
		video := head[0] == 'V'
		if video {
			alive(!seen)
			seen = true
		}
		if origin < 0 {
			// Nothing can be shown before the picture describes itself.
			if !video || !startsPicture(data) {
				continue
			}
			origin = at
		}
		if !video {
			next := sound + aacMS
			if sound < 0 || next > at+drift || next < at-drift {
				next = at
			}
			at, sound = next, next
		}
		held = append(held, piece{video, data, max(0, at-origin)})
		if video {
			pictures++
		} else {
			sounds++
		}
		if !started && (pictures < 3 || (sounds == 0 && at-origin < startMS)) {
			if waiting += len(data); waiting > heldMax {
				return errors.New("the camera does not get going")
			}
			continue
		}
		started = true
		for _, p := range held {
			if err := m.frame(p.video, p.data, p.ms); err != nil {
				return err
			}
		}
		held = held[:0]
	}
}

// startsPicture finds the description of the picture (SPS) that a decoder needs first.
func startsPicture(h264 []byte) bool {
	for i := 0; i+3 < len(h264); i++ {
		if h264[i] == 0 && h264[i+1] == 0 && h264[i+2] == 1 && h264[i+3]&0x1F == 7 {
			return true
		}
	}
	return false
}

// key asks Furbo for the current key of the camera and signs in again when the sign-in has ended.
// Furbo locks accounts that try too often, so after a refusal Doggofon waits.
func (d *Driver) key(ctx context.Context, c camera.Camera) (device, string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg := c.Config
	if v, ok := d.renewed[c.ID]; ok && v["device"] == cfg["device"] {
		cfg = v
	}
	if until := d.blocked[c.ID]; time.Now().Before(until) {
		return device{}, "", errors.New("furbo refused the sign-in, Doggofon tries again later")
	}
	list, err := d.cloud.devices(ctx, cfg["account"], cfg["token"])
	if isCode(err, codeSignIn) {
		var s signin
		var candidate string
		s, candidate, err = d.cloud.login(ctx, cfg["email"], cfg["secret"], cfg["client"], cfg["proof"])
		if err == nil && candidate != "" {
			err = errors.New("furbo wants a new code, remove the camera and add it again")
		}
		if err == nil {
			cfg = maps.Clone(cfg)
			cfg["account"], cfg["token"] = s.Account, s.Token
			if s.Proof != "" {
				cfg["proof"] = s.Proof
			}
			d.renewed[c.ID] = cfg
			if d.Save != nil {
				if err := d.Save(c.ID, cfg); err != nil {
					slog.Warn("furbo sign-in not kept", "err", err)
				}
			}
			slog.Info("signed in at furbo again", "camera", c.ID)
			list, err = d.cloud.devices(ctx, cfg["account"], cfg["token"])
		}
	}
	if err != nil {
		if ctx.Err() == nil {
			wait := 30 * time.Second // the internet may be back soon
			if e := new(apiError); errors.As(err, &e) || strings.Contains(err.Error(), "new code") {
				wait = 15 * time.Minute
			}
			d.blocked[c.ID] = time.Now().Add(wait)
		}
		return device{}, "", err
	}
	i := slices.IndexFunc(list, func(v device) bool { return v.ID == cfg["device"] })
	if i < 0 || strings.ContainsAny(list[i].UID+list[i].Access+list[i].DeviceToken+cfg["account"], "\r\n") {
		d.blocked[c.ID] = time.Now().Add(5 * time.Minute)
		return device{}, "", errors.New("furbo does not know this camera any more")
	}
	return list[i], cfg["account"], nil
}

// newID names this Doggofon for Furbo, which counts every new one as another phone.
func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0F|0x40, b[8]&0x3F|0x80
	return fmt.Sprintf("%X-%X-%X-%X-%X", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// tail keeps the end of what the link says; the library may be chatty.
type tail []byte

func (t *tail) Write(p []byte) (int, error) {
	*t = append(*t, p...)
	*t = (*t)[max(0, len(*t)-4096):]
	return len(p), nil
}

var reason = regexp.MustCompile(`(?m)^[a-zA-Z_0-9]+ -?\d+$`)

// reason is the last line of the link itself. What the library writes may contain keys.
func (t tail) reason() string {
	if all := reason.FindAll(t, -1); len(all) > 0 {
		return string(all[len(all)-1])
	}
	return "no reason given"
}
