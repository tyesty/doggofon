// Command sightcheck prints what the vision model finds in every second of video files; for
// tuning the limits in internal/vision.
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/tyesty/doggofon/internal/vision"
)

func main() {
	f, err := vision.New(".tools/libonnxruntime.dylib", "models/yolox_tiny.onnx")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	for _, name := range os.Args[1:] {
		cmd := exec.Command("ffmpeg", "-v", "error", "-i", name, "-an", "-vf",
			fmt.Sprintf("fps=1,scale=%d:%d:force_original_aspect_ratio=decrease,format=bgr24,pad=%d:%d:-1:-1:color=%s", vision.Size, vision.Size, vision.Size, vision.Size, vision.Pad),
			"-f", "rawvideo", "-")
		out, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, name, err)
			continue
		}
		buf := make([]byte, vision.FrameSize)
		for s := 0; ; s++ {
			if _, err := io.ReadFull(out, buf); err != nil {
				break
			}
			things, err := f.Things(buf)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Printf("%-14s %3d s", filepath.Base(name), s)
			for _, t := range things {
				if t.Score >= 0.2 {
					fmt.Printf("  %d:%.2f(%.0f%%)", t.Class, t.Score, 100*(t.X1-t.X0)*(t.Y1-t.Y0))
				}
			}
			fmt.Println()
		}
		_ = cmd.Wait()
	}
}
