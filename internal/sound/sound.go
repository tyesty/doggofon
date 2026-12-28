// Package sound recognises dog and other sounds in a mono 16 kHz signal with Google's YAMNet model.
package sound

import (
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
)

const (
	// SampleRate is the only rate YAMNet understands.
	SampleRate = 16000
	// Window is one YAMNet frame (0.975 s).
	Window = 15600
	// Hop is the step between two frames; half a window, so a short bark is never cut in two.
	Hop = Window / 2
)

// YAMNet takes anything quieter than about -55 dBFS for silence, and phones without their voice
// filters record a room that quietly. Quiet windows are therefore raised before the analysis,
// but only so far that the noise of an empty room stays silence.
const (
	boostTarget = -25.0 // dBFS
	boostMax    = 30.0  // dB
	boostPeak   = 0.9
)

//go:embed yamnet_class_map.csv
var classMap string

//go:embed groups.json
var groupsJSON []byte

// Group is one kind of sound Doggofon reports, made of one or more YAMNet classes.
type Group struct {
	ID        string   `json:"id"`
	Classes   []string `json:"classes"`
	Threshold float32  `json:"threshold"`
	// Fallback groups only count when no other group was heard ("some dog sound").
	Fallback bool `json:"fallback"`
	// Dog marks the sounds of the dog; only they count against its calm.
	Dog bool `json:"dog"`
	// Urgent sounds may break through a focus mode; those of the dog always do.
	Urgent bool `json:"urgent"`
	// Default is what happens until somebody chooses; empty means off.
	Default string `json:"default"`
	// Names and Push are the label and the message per language.
	Names map[string]string `json:"names"`
	Push  map[string]string `json:"push"`
	index []int
}

// Result is what was heard in one window.
type Result struct {
	// Scores holds the best class score per group id, 0..1.
	Scores map[string]float32
	// Heard is the dog group that is over its threshold with the best score, or "".
	Heard string
	// Others are all other groups over their threshold. They never hide a dog sound.
	Others []string
	// Vague is set when only a fallback group was heard.
	Vague bool
	// Top is the class with the best score of all 521, for tuning.
	Top      string
	TopScore float32
	// Level is the loudness in dBFS (-100 = digital silence).
	Level float64
}

// Classifier runs the model. It is safe for concurrent use.
type Classifier struct {
	mu      sync.Mutex
	session *ort.DynamicAdvancedSession
	outputs int
	scores  int
	groups  []Group
	names   []string
}

// New loads the ONNX runtime library and the model.
func New(library, model string) (*Classifier, error) {
	groups, classNames, err := catalog()
	if err != nil {
		return nil, err
	}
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
	if len(in) != 1 {
		return nil, fmt.Errorf("model: expected one input, got %d", len(in))
	}
	c := &Classifier{groups: groups, names: classNames, outputs: len(out), scores: -1}
	names := make([]string, len(out))
	for i, o := range out {
		names[i] = o.Name
		if d := o.Dimensions; len(d) == 2 && d[1] == 521 {
			c.scores = i
		}
	}
	if c.scores < 0 {
		return nil, fmt.Errorf("model: no output with 521 classes")
	}
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, err
	}
	defer opts.Destroy()
	// One window takes a few milliseconds; more threads would only burn power.
	if err := opts.SetIntraOpNumThreads(1); err != nil {
		return nil, err
	}
	c.session, err = ort.NewDynamicAdvancedSession(model, []string{in[0].Name}, names, opts)
	return c, err
}

var catalog = func() func() ([]Group, []string, error) {
	var once sync.Once
	var groups []Group
	var names []string
	var err error
	return func() ([]Group, []string, error) {
		once.Do(func() { groups, names, err = loadGroups() })
		return groups, names, err
	}
}()

// Groups returns every kind of sound Doggofon knows.
func Groups() []Group {
	groups, _, _ := catalog()
	return groups
}

// Find returns the group with this id.
func Find(id string) (Group, bool) {
	for _, g := range Groups() {
		if g.ID == id {
			return g, true
		}
	}
	return Group{}, false
}

// IsDog tells whether the kind is a sound of the dog.
func IsDog(id string) bool {
	g, ok := Find(id)
	return ok && g.Dog
}

// Close frees the model.
func (c *Classifier) Close() error { return c.session.Destroy() }

// Classify analyses one window of samples in the range -1..1.
func (c *Classifier) Classify(samples []float32) (Result, error) {
	if len(samples) != Window {
		return Result{}, fmt.Errorf("need %d samples, got %d", Window, len(samples))
	}
	res := Result{Scores: make(map[string]float32, len(c.groups)), Level: Level(samples)}
	input, err := ort.NewTensor(ort.NewShape(Window), boost(samples, res.Level))
	if err != nil {
		return res, err
	}
	defer input.Destroy()
	out := make([]ort.Value, c.outputs)
	c.mu.Lock()
	err = c.session.Run([]ort.Value{input}, out)
	c.mu.Unlock()
	defer func() {
		for _, o := range out {
			if o != nil {
				o.Destroy()
			}
		}
	}()
	if err != nil {
		return res, err
	}
	t, ok := out[c.scores].(*ort.Tensor[float32])
	if !ok {
		return res, fmt.Errorf("unexpected score type")
	}
	all := t.GetData()
	for i, v := range all {
		if v > res.TopScore {
			res.TopScore, res.Top = v, c.names[i%521]
		}
	}
	var best float32
	var fallback string
	for _, g := range c.groups {
		var top float32
		for frame := 0; frame+521 <= len(all); frame += 521 {
			for _, i := range g.index {
				top = max(top, all[frame+i])
			}
		}
		res.Scores[g.ID] = top
		// Compare how far each group is over its own threshold, not the raw scores.
		rel := top / g.Threshold
		switch {
		case rel < 1:
		case !g.Dog:
			res.Others = append(res.Others, g.ID)
		case g.Fallback:
			fallback = g.ID
		case rel > best:
			best, res.Heard = rel, g.ID
		}
	}
	if res.Heard == "" {
		res.Heard, res.Vague = fallback, fallback != ""
	}
	return res, nil
}

// boost returns a raised copy of a quiet window; loud ones stay as they are.
func boost(samples []float32, level float64) []float32 {
	var peak float64
	for _, s := range samples {
		peak = max(peak, math.Abs(float64(s)))
	}
	if peak == 0 {
		return samples
	}
	gain := min(math.Pow(10, min(boostTarget-level, boostMax)/20), boostPeak/peak)
	if gain <= 1 {
		return samples
	}
	out := make([]float32, len(samples))
	for i, s := range samples {
		out[i] = s * float32(gain)
	}
	return out
}

// Level returns the loudness of the samples in dBFS.
func Level(samples []float32) float64 {
	var sum float64
	for _, s := range samples {
		sum += float64(s) * float64(s)
	}
	if len(samples) == 0 || sum == 0 {
		return -100
	}
	return max(-100, 10*math.Log10(sum/float64(len(samples))))
}

func loadGroups() ([]Group, []string, error) {
	rows, err := csv.NewReader(strings.NewReader(classMap)).ReadAll()
	if err != nil {
		return nil, nil, err
	}
	index := map[string]int{}
	var names []string
	for i, r := range rows[1:] {
		index[r[2]] = i
		names = append(names, r[2])
	}
	var f struct {
		Groups []Group `json:"groups"`
	}
	if err := json.Unmarshal(groupsJSON, &f); err != nil {
		return nil, nil, err
	}
	for i := range f.Groups {
		g := &f.Groups[i]
		if g.Threshold <= 0 {
			return nil, nil, fmt.Errorf("group %q needs a threshold", g.ID)
		}
		for _, lang := range []string{"de", "en"} {
			if g.Names[lang] == "" || g.Push[lang] == "" {
				return nil, nil, fmt.Errorf("group %q needs a name and a message in %q", g.ID, lang)
			}
		}
		for _, name := range g.Classes {
			n, ok := index[name]
			if !ok {
				return nil, nil, fmt.Errorf("group %q: unknown class %q", g.ID, name)
			}
			g.index = append(g.index, n)
		}
	}
	return f.Groups, names, nil
}
