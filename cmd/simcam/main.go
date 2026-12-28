// Command simcam is a pan and tilt camera that only exists on this machine: it speaks ONVIF and
// films a wide picture of a room with a dog in it, so turning and following can be tried out
// without a motor and without bothering a dog.
//
//	simcam -room room.png -dog dog.png -rtsp rtsp://127.0.0.1:8557/sim [-listen 127.0.0.1:2021]
//	curl '127.0.0.1:2021/dog?to=60&speed=12'
//
// It needs an RTSP server that takes the stream, such as go2rtc with an empty stream "sim".
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/draw"
	_ "image/png"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/tyesty/doggofon/internal/camera/cameratest"
)

const (
	width, height, fps = 900, 500, 10
	perDegree          = 10 // pixels; the picture is as wide as that of cameratest.Sim
	dogTilt            = -12
)

func main() {
	room := flag.String("room", "", "PNG of the room, 10 pixels for every degree, straight ahead in the middle")
	dog := flag.String("dog", "", "PNG of the dog, with a transparent background")
	out := flag.String("rtsp", "", "address the stream is sent to")
	listen := flag.String("listen", "127.0.0.1:2021", "address of the ONVIF service")
	flag.Parse()
	wide, pet := load(*room), load(*dog)

	sim := cameratest.NewSim()
	port := func() string { _, p, _ := net.SplitHostPort(*listen); return ":" + p }()
	mux := http.NewServeMux()
	mux.Handle("/", (&cameratest.Onvif{Sim: sim, User: "sim", Password: "sim", Stream: *out}).WithPort(port))
	w := walk{since: time.Now()}
	mux.HandleFunc("/dog", func(rw http.ResponseWriter, r *http.Request) {
		to, err1 := strconv.ParseFloat(r.FormValue("to"), 64)
		speed, err2 := strconv.ParseFloat(r.FormValue("speed"), 64)
		if err1 == nil && err2 == nil {
			w.start(to, speed)
		}
		pan, tilt := sim.At()
		x, y, in := sim.See(w.at(), dogTilt)
		fmt.Fprintf(rw, "dog %.0f camera %.0f %.0f picture %.2f %.2f %v\n", w.at(), pan, tilt, x, y, in)
	})
	go func() { log.Fatal(http.ListenAndServe(*listen, mux)) }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "rawvideo", "-pix_fmt", "rgba", "-s", fmt.Sprintf("%dx%d", width, height), "-r", strconv.Itoa(fps), "-i", "-",
		"-f", "lavfi", "-i", "anoisesrc=a=0.005:r=48000", "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-g", strconv.Itoa(fps), "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-f", "rtsp", "-rtsp_transport", "tcp", *out)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		log.Fatal(err)
	}
	frame := image.NewRGBA(image.Rect(0, 0, width, height))
	for range time.Tick(time.Second / fps) {
		if ctx.Err() != nil {
			_ = cmd.Wait() // or ffmpeg would go on without a picture
			return
		}
		pan, tilt := sim.At()
		middle := wide.Bounds().Size().Div(2)
		draw.Draw(frame, frame.Bounds(), image.Black, image.Point{}, draw.Src)
		draw.Draw(frame, frame.Bounds(), wide, image.Pt(middle.X+int(pan*perDegree)-width/2, middle.Y-int(tilt*perDegree)-height/2), draw.Over)
		x, y, _ := sim.See(w.at(), dogTilt)
		size := pet.Bounds().Size()
		at := image.Pt(int(x*width)-size.X/2, int(y*height)-size.Y/2)
		draw.Draw(frame, image.Rectangle{Min: at, Max: at.Add(size)}, pet, image.Point{}, draw.Over)
		if _, err := in.Write(frame.Pix); err != nil {
			log.Fatal(err, cmd.Wait())
		}
	}
}

func load(name string) image.Image {
	f, err := os.Open(name)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	m, _, err := image.Decode(f)
	if err != nil {
		log.Fatal(name, ": ", err)
	}
	return m
}

// walk moves the dog, in degrees.
type walk struct {
	mu              sync.Mutex
	from, to, speed float64
	since           time.Time
}

func (w *walk) at() float64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	way := min(time.Since(w.since).Seconds()*w.speed, math.Abs(w.to-w.from))
	return w.from + math.Copysign(way, w.to-w.from)
}

func (w *walk) start(to, speed float64) {
	now := w.at()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.from, w.to, w.speed, w.since = now, to, speed, time.Now()
}
