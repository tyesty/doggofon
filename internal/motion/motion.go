// Package motion measures how much of a small grey picture changes between frames.
package motion

const (
	Width  = 160
	Height = 90
	// FPS is how many frames per second the detector expects.
	FPS = 4
	// FrameSize is the size of one grey frame in bytes.
	FrameSize = Width * Height

	// pixelDelta is the brightness step (0..255) from which a pixel counts as changed.
	pixelDelta = 16
	// lightChange is the share of changed pixels from which it is the light (or the camera)
	// that changed and not something in the picture.
	lightChange = 0.6
	// lag is how many frames back the comparison goes: half a second makes slow walking visible.
	lag = 2
)

// Detector compares each frame with an earlier one.
type Detector struct {
	past  [][]byte
	quiet int
	heat  []uint16
	raw   float64
}

// Raw is the share of the last frame even when it was the light or the camera that changed.
func (d *Detector) Raw() float64 { return d.raw }

// Heat tells for every pixel how often it changed since the last call.
func (d *Detector) Heat() []uint16 {
	h := d.heat
	d.heat = nil
	return h
}

// Add takes the next frame and returns the share of changed pixels, 0..1.
func (d *Detector) Add(frame []byte) float64 {
	cp := append([]byte(nil), frame...)
	d.past = append(d.past, cp)
	d.raw = 0
	if len(d.past) <= lag {
		return 0
	}
	old := d.past[0]
	d.past = d.past[1:]
	changed := 0
	for i, p := range cp {
		diff := int(p) - int(old[i])
		if diff > pixelDelta || diff < -pixelDelta {
			changed++
		}
	}
	share := float64(changed) / float64(len(cp))
	d.raw = share
	if share > lightChange {
		// Skip until both compared frames show the new light.
		d.quiet = lag
		return 0
	}
	if d.quiet > 0 {
		d.quiet--
		return 0
	}
	if d.heat == nil {
		d.heat = make([]uint16, FrameSize)
	}
	for i, p := range cp {
		if diff := int(p) - int(old[i]); diff > pixelDelta || diff < -pixelDelta {
			d.heat[i]++
		}
	}
	return share
}
