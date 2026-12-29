// Package capture reads a camera with ffmpeg: sound and small grey pictures for the analysis,
// and short segments on disk from which clips are cut.
package capture

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tyesty/doggofon/internal/motion"
	"github.com/tyesty/doggofon/internal/sound"
	"github.com/tyesty/doggofon/internal/vision"
)

const (
	segmentSeconds = 2
	// keepSegments is how far back a clip can reach. It includes the wait for the clips of all
	// other cameras.
	keepSegments = 5 * time.Minute
	// stall ends ffmpeg when a stream delivers nothing for this long.
	stall = 10 * time.Second
)

// steady picks so many pictures a second. The fps filter would hold them back until the next one,
// too long to follow the dog.
func steady(perSecond int) string {
	return fmt.Sprintf(`select='isnan(prev_selected_t)+not(eq(floor(t*%d)\,floor(prev_selected_t*%d)))'`, perSecond, perSecond)
}

// Camera reads one stream until its context ends.
type Camera struct {
	FFmpeg, URL string
	// Dir holds the rolling segments.
	Dir     string
	OnSound func(samples []float32)
	OnFrame func(n int, frame []byte)
	// OnPicture gets small colour pictures, as many as frames. While it is busy, it misses some,
	// so what it gets is always fresh. Optional.
	// The numbers tell which frame and which picture belong together; they begin again with every
	// connection.
	OnPicture func(n int, picture []byte)

	live live
}

// Run blocks until the context ends and reconnects whenever a stream breaks.
func (c *Camera) Run(ctx context.Context) {
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		slog.Error("segments", "err", err)
		return
	}
	done := make(chan struct{}, 3)
	go func() { c.repeat(ctx, c.readSound); done <- struct{}{} }()
	go func() { c.repeat(ctx, c.readPicture); done <- struct{}{} }()
	go func() { c.clean(ctx); done <- struct{}{} }()
	for range 3 {
		<-done
	}
}

func (c *Camera) repeat(ctx context.Context, read func(context.Context) error) {
	for ctx.Err() == nil {
		if end, there := probe(ctx, c.URL); there {
			err := read(ctx)
			end()
			if err != nil && ctx.Err() == nil {
				slog.Debug("stream ended", "dir", filepath.Base(c.Dir), "err", err)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

func (c *Camera) input() []string {
	return []string{"-hide_banner", "-nostdin", "-v", "error", "-fflags", "nobuffer",
		// With more threads, ffmpeg decodes ahead and hands each picture out a second late.
		"-threads", "1", "-analyzeduration", "2000000", "-rtsp_transport", "tcp",
		// Twice as much as 4K; a broken camera must not use up the memory.
		"-max_pixels", "16600000", "-i", c.URL}
}

func (c *Camera) readSound(ctx context.Context) error {
	args := append(c.input(), "-vn", "-map", "0:a:0", "-ac", "1", "-ar", strconv.Itoa(sound.SampleRate), "-f", "s16le", "pipe:1")
	window := make([]float32, 0, sound.Window)
	return c.stream(ctx, args, nil, 3200, func(raw []byte) {
		for i := 0; i+1 < len(raw); i += 2 {
			window = append(window, float32(int16(binary.LittleEndian.Uint16(raw[i:])))/math.MaxInt16)
			if len(window) == sound.Window {
				c.OnSound(window)
				window = append(window[:0], window[sound.Hop:]...)
			}
		}
	})
}

func (c *Camera) readPicture(ctx context.Context) error {
	args := append(c.input(),
		"-map", "0:v:0", "-vf", steady(motion.FPS)+fmt.Sprintf(",scale=%d:%d:flags=area,format=gray", motion.Width, motion.Height), "-fps_mode", "passthrough", "-f", "rawvideo", "pipe:1",
		// Encoded again, because phones send key frames rarely and turn the picture.
		"-map", "0:v:0", "-map", "0:a:0?", "-vf", "fps=10,scale=640:640:force_original_aspect_ratio=decrease:force_divisible_by=2,format=yuv420p",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "28", "-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%d)", segmentSeconds),
		"-c:a", "aac", "-b:a", "64k", "-ac", "1", "-ar", "44100",
		"-f", "segment", "-segment_time", strconv.Itoa(segmentSeconds), "-segment_format", "mpegts",
		// Without this, every segment counts its packets from zero again, which players take for damage.
		"-individual_header_trailer", "0", "-strftime", "1", filepath.Join(c.Dir, "%s.ts"),
		"-map", "0:v:0", "-vf", steady(motion.FPS)+fmt.Sprintf(",scale=%d:%d:force_original_aspect_ratio=decrease,format=bgr24,pad=%d:%d:-1:-1:color=%s", vision.Size, vision.Size, vision.Size, vision.Size, vision.Pad),
		"-fps_mode", "passthrough", "-f", "rawvideo", "pipe:3")
	c.live.begin(time.Now())
	n := 0
	return c.stream(ctx, args, c.readColor, motion.FrameSize, func(frame []byte) {
		c.OnFrame(n, frame)
		n++
	})
}

// readColor passes the colour pictures on until ffmpeg ends.
func (c *Camera) readColor(in io.Reader) {
	type picture struct {
		n   int
		raw []byte
	}
	fresh, spare := make(chan picture, 1), make(chan []byte, 3)
	for range cap(spare) {
		spare <- make([]byte, vision.FrameSize)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for p := range fresh {
			if c.OnPicture != nil {
				c.OnPicture(p.n, p.raw)
			}
			spare <- p.raw
		}
	}()
	defer func() { close(fresh); <-done }()
	for n := 0; ; n++ {
		buf := <-spare
		if _, err := io.ReadFull(in, buf); err != nil {
			return
		}
		select {
		case old := <-fresh:
			spare <- old.raw // nobody had time for it
		default:
		}
		fresh <- picture{n, buf}
	}
}

// stream runs ffmpeg and passes its output on in chunks of the given size. What ffmpeg writes to
// pipe:3 goes to extra, if given.
func (c *Camera) stream(ctx context.Context, args []string, extra func(io.Reader), size int, handle func([]byte)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.FFmpeg, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second
	var errText tail
	cmd.Stderr = &errText
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if extra != nil {
		r, w, err := os.Pipe()
		if err != nil {
			return err
		}
		cmd.ExtraFiles = []*os.File{w}
		done := make(chan struct{})
		go func() { defer close(done); extra(r) }()
		defer func() { r.Close(); <-done }()
		defer w.Close()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	for _, f := range cmd.ExtraFiles {
		f.Close() // only ffmpeg writes, so its end is the end
	}
	watchdog := time.AfterFunc(stall, cancel)
	defer watchdog.Stop()
	buf := make([]byte, size)
	for {
		if _, err := io.ReadFull(out, buf); err != nil {
			break
		}
		watchdog.Reset(stall)
		handle(buf)
	}
	cancel()
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("%w: %s", err, errText.text())
	}
	return nil
}

// tail keeps the end of ffmpeg's messages.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 400 {
		t.b = t.b[len(t.b)-400:]
	}
	return len(p), nil
}

func (t *tail) text() string { return strings.TrimSpace(string(t.b)) }

func (c *Camera) clean(ctx context.Context) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		for _, s := range segments(c.Dir) {
			if time.Since(s.start) > keepSegments {
				os.Remove(s.path)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type segment struct {
	path  string
	start time.Time
}

func segments(dir string) []segment {
	files, _ := filepath.Glob(filepath.Join(dir, "*.ts"))
	var list []segment
	for _, f := range files {
		if n, err := strconv.ParseInt(strings.TrimSuffix(filepath.Base(f), ".ts"), 10, 64); err == nil {
			list = append(list, segment{f, time.Unix(n, 0)})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].start.Before(list[j].start) })
	return list
}

// Clip writes what the camera saw between from and to as an MP4. The segments only start at
// whole seconds, so it is exact to about one second.
func Clip(ctx context.Context, ffmpeg, dir string, from, to time.Time, target string) error {
	var parts []string
	var first time.Time
	for _, s := range segments(dir) {
		if s.start.Add(segmentSeconds*time.Second).After(from) && s.start.Before(to) {
			if parts == nil {
				first = s.start
			}
			parts = append(parts, s.path)
		}
	}
	if len(parts) == 0 {
		return fmt.Errorf("no recording for this time")
	}
	// Without a recording from the beginning the clip starts with what there is.
	skip := max(0, from.Sub(first))
	length := to.Sub(first) - skip
	seconds := func(d time.Duration) string { return strconv.FormatFloat(d.Seconds(), 'f', 3, 64) }
	tmp := target + ".part"
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-nostdin", "-v", "error", "-y", "-i", "concat:"+strings.Join(parts, "|"),
		// Encoded again, because a copy can only be cut at key frames.
		"-ss", seconds(skip), "-t", seconds(length), "-c:v", "libx264", "-preset", "veryfast", "-crf", "26", "-threads", "2", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "64k", "-movflags", "+faststart", "-f", "mp4", tmp)
	if out, err := cmd.CombinedOutput(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return os.Rename(tmp, target)
}
