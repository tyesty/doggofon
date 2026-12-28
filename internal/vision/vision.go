// Package vision finds the dog and people in a picture with the YOLOX model.
package vision

import (
	"fmt"
	"math"
	"sort"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
)

const (
	// Size is the edge of the square picture the model takes, in pixels.
	Size = 416
	// FrameSize is one such picture in bytes: blue, green and red for every pixel.
	FrameSize = Size * Size * 3
	// Pad fills what a wide or tall picture leaves free.
	Pad = "0x727272"
)

// Box is a place in the picture, 0..1 from the top left corner of the square.
type Box struct{ X0, Y0, X1, Y1 float64 }

// Grow makes a box larger on every side, by a share of its own size.
func (b Box) Grow(by float64) Box {
	w, h := (b.X1-b.X0)*by, (b.Y1-b.Y0)*by
	return Box{b.X0 - w, b.Y0 - h, b.X1 + w, b.Y1 + h}
}

// Has tells whether a point lies inside.
func (b Box) Has(x, y float64) bool { return x >= b.X0 && x < b.X1 && y >= b.Y0 && y < b.Y1 }

func (b Box) area() float64 { return max(0, b.X1-b.X0) * max(0, b.Y1-b.Y0) }

// Same tells whether two boxes are about the same place.
func (b Box) Same(o Box) bool { return shared(b, o) > 0.5 }

// shared is how much two boxes have in common, 0..1.
func shared(a, b Box) float64 {
	both := Box{max(a.X0, b.X0), max(a.Y0, b.Y0), min(a.X1, b.X1), min(a.Y1, b.Y1)}.area()
	if both == 0 {
		return 0
	}
	return both / (a.area() + b.area() - both)
}

// Thing is something that was found.
type Thing struct {
	Box
	Class int
	Score float64
}

// COCO classes. From above or curled up, a dog is easily taken for another animal; there is no
// bear or sheep in a living room.
const person = 0

var animals = map[int]bool{15: true, 16: true, 17: true, 18: true, 19: true, 21: true} // cat, dog, horse, sheep, cow, bear

const (
	// A dog that is overlooked only makes a movement unclear, a wrong one is worse: soft toys and
	// cushions reach 0.48, a dog in full view mostly more than 0.5.
	dogScore    = 0.5
	personScore = 0.45
	overlap     = 0.45
)

// Seen is what Doggofon wants to know about a picture.
type Seen struct{ Dogs, People []Box }

// Finder runs the model. It is safe for concurrent use.
type Finder struct {
	mu      sync.Mutex
	session *ort.DynamicAdvancedSession
	input   *ort.Tensor[float32]
}

// New loads the model; library is the ONNX runtime.
func New(library, model string) (*Finder, error) {
	if !ort.IsInitialized() {
		ort.SetSharedLibraryPath(library)
		if err := ort.InitializeEnvironment(); err != nil {
			return nil, fmt.Errorf("onnxruntime: %w", err)
		}
	}
	in, out, err := ort.GetInputOutputInfo(model)
	if err != nil {
		return nil, fmt.Errorf("model: %w", err)
	}
	if len(in) != 1 || len(out) != 1 {
		return nil, fmt.Errorf("model: expected one input and one output")
	}
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, err
	}
	defer opts.Destroy()
	// Sound must not wait for pictures, so one core is all this gets.
	if err := opts.SetIntraOpNumThreads(1); err != nil {
		return nil, err
	}
	f := &Finder{}
	if f.input, err = ort.NewEmptyTensor[float32](ort.NewShape(1, 3, Size, Size)); err != nil {
		return nil, err
	}
	f.session, err = ort.NewDynamicAdvancedSession(model, []string{in[0].Name}, []string{out[0].Name}, opts)
	return f, err
}

// Close frees the model.
func (f *Finder) Close() {
	_ = f.session.Destroy()
	_ = f.input.Destroy()
}

// Look finds the dogs and people in one picture of FrameSize bytes. The boxes are given in
// shares of the picture itself, without the bars around it.
func (f *Finder) Look(frame []byte) (Seen, error) {
	things, err := f.Things(frame)
	if err != nil {
		return Seen{}, err
	}
	var s Seen
	p := picture(frame)
	for _, t := range things {
		w, h := p.X1-p.X0, p.Y1-p.Y0
		t.Box = Box{(t.X0 - p.X0) / w, (t.Y0 - p.Y0) / h, (t.X1 - p.X0) / w, (t.Y1 - p.Y0) / h}
		switch {
		case t.Class == person && t.Score >= personScore:
			s.People = append(s.People, t.Box)
		case animals[t.Class] && t.Score >= dogScore:
			s.Dogs = append(s.Dogs, t.Box)
		}
	}
	return s, nil
}

// picture is the part of the square that is not padding.
func picture(frame []byte) Box {
	pad := func(x, y int) bool {
		i := (y*Size + x) * 3
		return frame[i] == 0x72 && frame[i+1] == 0x72 && frame[i+2] == 0x72
	}
	bar := func(at func(i, j int) bool) int {
		for i := range Size / 2 {
			for j := range Size {
				if !at(i, j) {
					return i
				}
			}
		}
		return 0
	}
	left := bar(func(i, j int) bool { return pad(i, j) })
	right := bar(func(i, j int) bool { return pad(Size-1-i, j) })
	top := bar(func(i, j int) bool { return pad(j, i) })
	bottom := bar(func(i, j int) bool { return pad(j, Size-1-i) })
	return Box{float64(left) / Size, float64(top) / Size, 1 - float64(right)/Size, 1 - float64(bottom)/Size}
}

// Things lists everything with a score of at least 0.1, the surest first.
func (f *Finder) Things(frame []byte) ([]Thing, error) {
	if len(frame) != FrameSize {
		return nil, fmt.Errorf("picture has %d bytes", len(frame))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	data := f.input.GetData()
	for i := range Size * Size {
		for c := range 3 {
			data[c*Size*Size+i] = float32(frame[i*3+c])
		}
	}
	out := []ort.Value{nil}
	if err := f.session.Run([]ort.Value{f.input}, out); err != nil {
		return nil, err
	}
	defer out[0].Destroy()
	t, ok := out[0].(*ort.Tensor[float32])
	if !ok {
		return nil, fmt.Errorf("model: unexpected output")
	}
	return parse(t.GetData())
}

// parse reads the model's answer: per cell of three grids the box, how sure it is that there is
// something, and a score for each of 80 classes.
func parse(raw []float32) ([]Thing, error) {
	const row = 85
	var list []Thing
	i := 0
	for _, stride := range []int{8, 16, 32} {
		n := Size / stride
		for y := range n {
			for x := range n {
				if i+row > len(raw) {
					return nil, fmt.Errorf("model: answer too short")
				}
				r := raw[i : i+row]
				i += row
				best, class := float32(0), 0
				for c, s := range r[5:] {
					if s > best {
						best, class = s, c
					}
				}
				score := float64(r[4] * best)
				if score < 0.1 {
					continue
				}
				scale := float64(stride) / Size
				cx, cy := (float64(r[0])+float64(x))*scale, (float64(r[1])+float64(y))*scale
				w, h := math.Exp(float64(r[2]))*scale, math.Exp(float64(r[3]))*scale
				list = append(list, Thing{Box{cx - w/2, cy - h/2, cx + w/2, cy + h/2}, class, score})
			}
		}
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].Score > list[b].Score })
	// The same thing is found several times; the surest one stays.
	var out []Thing
next:
	for _, t := range list {
		for _, o := range out {
			if shared(t.Box, o.Box) > overlap && (t.Class == o.Class || animals[t.Class] && animals[o.Class]) {
				continue next
			}
		}
		out = append(out, t)
	}
	return out, nil
}
