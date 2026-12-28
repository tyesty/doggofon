// Package camera is where kinds of cameras plug in. The rest of Doggofon only knows the interfaces
// here: a new kind of camera is one new Driver, and what it can do beyond picture and sound is
// a Control. Watching, clips and following the dog never ask what kind a camera is.
package camera

import (
	"context"
	"errors"
	"io"
	"time"
)

// Config holds what somebody entered for a camera, by the key of the field. It may contain
// passwords and is never given out.
type Config map[string]string

// Camera is one camera that was set up.
type Camera struct {
	ID     string
	Config Config
}

// Driver is one kind of camera.
type Driver interface {
	// Info describes the kind and what has to be entered for it.
	Info() Info
	// Check cleans what was entered. What the person can correct comes back as Invalid.
	Check(ctx context.Context, c Config) (Config, error)
	// Source tells where picture and sound come from.
	Source(c Config) (Source, error)
}

// Info describes a kind of camera. Its name and those of the fields are texts:
// camera.<kind>, camera.<kind>.<field> and camera.<kind>.<field>.help.
type Info struct {
	Kind string
	Icon Icon
	// Publishes is set when the device sends by itself, as a phone does, instead of being asked.
	Publishes bool
	Fields    []Field
	// Hidden kinds cannot be added, but existing cameras go on.
	Hidden bool
}

// Icon is a symbol that the web page and the app both know.
type Icon string

const (
	IconPhone  Icon = "phone"
	IconCamera Icon = "camera"
	IconFilm   Icon = "film"
)

// Field is something to enter for a camera.
type Field struct {
	Key         string
	Type        FieldType
	Placeholder string
	// Help is set when there is a text that explains the field.
	Help bool
	// Later is set when the field only appears after Check asked for it.
	Later bool
	// Options are the choices of a Choice.
	Options []string
}

// FieldType is how a field is shown.
type FieldType string

const (
	Text   FieldType = "text"
	Secret FieldType = "secret"
	Choice FieldType = "choice"
)

// Invalid is a wrong entry; its text is a code that the interface translates.
type Invalid string

func (e Invalid) Error() string { return string(e) }

// Ask means that the entries are fine but one more field is needed, such as a code that was just
// sent; its text is the key of that field.
type Ask string

func (e Ask) Error() string { return "needs " + string(e) }

// Source is where picture and sound come from. An empty one means that the device publishes.
// It has no place for commands, so no driver can make Doggofon run one.
type Source struct {
	// RTSP is an rtsp or rtsps address.
	RTSP string
	// File is a recording that is played again and again, for tests.
	File string
	// Own is set when the driver fetches picture and sound itself; it is a Streamer then.
	Own bool
}

// Streamer is a driver for cameras that speak no open protocol.
type Streamer interface {
	Driver
	// Stream writes an MPEG transport stream with H.264 and AAC until the context ends.
	Stream(ctx context.Context, c Camera, w io.Writer) error
}

// Controllable is a driver whose cameras can do more than film.
type Controllable interface {
	Driver
	// Can tells what a camera is able to do without asking it, so it holds while the camera is
	// switched off, too. ok is false when that is not known.
	Can(c Config) (can Can, ok bool)
	// Control asks the camera itself: two cameras of the same kind may differ.
	Control(ctx context.Context, c Camera) (Control, error)
}

// Treater is a driver whose cameras can give the dog a treat.
type Treater interface {
	Driver
	// Treat gives one treat. It never tries twice: ErrUnsure means that there may have been one.
	Treat(ctx context.Context, c Camera) error
}

// ErrUnsure means that the camera did not say whether it obeyed.
var ErrUnsure = errors.New("the camera did not confirm")

// Can is what a camera is able to do.
type Can struct{ Move, Places bool }

// Control is what one camera can do; nil means that it cannot.
type Control struct {
	Move    Mover
	Zoom    Zoomer
	Presets Presets
}

// Mover pans and tilts.
type Mover interface {
	// Move turns with a speed from -1 to 1, to the right and up. It ends by itself after the
	// given time, so that a lost connection never leaves the camera turning. A new call
	// replaces the one before.
	Move(ctx context.Context, pan, tilt float64, d time.Duration) error
	Stop(ctx context.Context) error
}

// Zoomer changes how much is in the picture.
type Zoomer interface {
	// Zoom limits: 1 is the normal picture, 2 shows half of its width, 0.5 twice as much.
	Limits(ctx context.Context) (from, to float64, err error)
	// Zoom sets the factor; what is out of the limits becomes the nearest possible one.
	Zoom(ctx context.Context, factor float64) error
}

// Presets are places the camera has stored.
type Presets interface {
	List(ctx context.Context) ([]Preset, error)
	GoTo(ctx context.Context, id string) error
	// Save stores where the camera looks right now.
	Save(ctx context.Context, name string) error
	Remove(ctx context.Context, id string) error
}

// Preset is one stored place.
type Preset struct{ ID, Name string }
