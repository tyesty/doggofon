// Command soundcheck prints what the classifier hears in audio files; for tuning groups.json.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/tyesty/doggofon/internal/sound"
)

func main() {
	level := flag.Float64("level", 0, "bring each file's loudest second to this level in dBFS first")
	windows := flag.Bool("windows", false, "print every window with the best of all classes")
	flag.Parse()
	c, err := sound.New(".tools/libonnxruntime.dylib", "models/yamnet.onnx")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer c.Close()
	var spent time.Duration
	var n int
	for _, f := range flag.Args() {
		raw, err := exec.Command("ffmpeg", "-v", "error", "-i", f, "-ac", "1", "-ar", "16000", "-f", "f32le", "-").Output()
		if err != nil {
			fmt.Fprintln(os.Stderr, f, err)
			continue
		}
		pcm := make([]float32, len(raw)/4)
		for i := range pcm {
			pcm[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
		}
		if *level < 0 {
			loudest := -100.0
			for i := 0; i+sound.Window <= len(pcm); i += sound.Hop {
				loudest = max(loudest, sound.Level(pcm[i:i+sound.Window]))
			}
			gain := float32(math.Pow(10, (*level-loudest)/20))
			for i := range pcm {
				// Whole 16-bit steps, as a real quiet recording has them.
				pcm[i] = float32(math.Round(float64(pcm[i]*gain)*32768) / 32768)
			}
		}
		top, heard := map[string]float32{}, map[string]int{}
		for i := 0; i+sound.Window <= len(pcm); i += sound.Hop {
			start := time.Now()
			r, err := c.Classify(pcm[i : i+sound.Window])
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			spent += time.Since(start)
			n++
			for k, v := range r.Scores {
				top[k] = max(top[k], v)
			}
			if *windows {
				fmt.Printf("%6.1f s %6.1f dB  %.2f %-28s", float64(i)/sound.SampleRate, r.Level, r.TopScore, r.Top)
				for _, g := range sound.Groups() {
					if v := r.Scores[g.ID]; v >= 0.1 {
						fmt.Printf(" %s=%.2f", g.ID, v)
					}
				}
				fmt.Println(" heard", strings.Join(append(r.Others, r.Heard), " "))
			}
			if r.Heard != "" {
				heard[r.Heard]++
			}
			for _, o := range r.Others {
				heard[o]++
			}
		}
		fmt.Printf("%-40s", filepath.Base(f))
		for _, g := range sound.Groups() {
			fmt.Printf(" %s=%.2f", g.ID, top[g.ID])
		}
		fmt.Println(" heard", heard)
	}
	fmt.Printf("%d windows, %.1f ms each\n", n, float64(spent.Microseconds())/1000/float64(max(n, 1)))
}
