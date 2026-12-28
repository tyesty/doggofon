// Command onvifcheck asks an ONVIF camera what it can do, to get to know a new model.
//
//	DOGGOFON_CAMERA_PASSWORD=… onvifcheck [-turn] [-probe] [-v] <host[:port]> <user>
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
)

func main() {
	turn := flag.Bool("turn", false, "turn a little to the right, left, up and down")
	probe := flag.Bool("probe", false, "try several spellings of the command that turns the camera")
	verbose := flag.Bool("v", false, "print every SOAP exchange with the camera")
	flag.Parse()
	if flag.NArg() != 2 {
		log.Fatal("usage: onvifcheck [-turn] [-probe] [-v] <host[:port]> <user>, password in DOGGOFON_CAMERA_PASSWORD")
	}
	if *verbose {
		camera.SetTrace(func(path string, status int, request, response []byte) {
			fmt.Fprintf(os.Stderr, "\n>>> POST %s\n%s\n<<< %d (%d bytes)\n%s\n", path, trim(request), status, len(response), trim(response))
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	d := camera.NewONVIF()
	c, err := d.Check(ctx, camera.Config{"host": flag.Arg(0), "user": flag.Arg(1), "password": os.Getenv("DOGGOFON_CAMERA_PASSWORD")})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("port:  ", c["port"])
	fmt.Println("stream:", c["stream"])
	a, err := d.Abilities(ctx, c)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("turns: %v, zooms: %v, places: %d\n", a.Turns, a.Zooms, a.Presets)
	ctl, err := d.Control(ctx, camera.Camera{Config: c})
	if err != nil {
		log.Fatal(err)
	}
	if ctl.Presets != nil {
		list, err := ctl.Presets.List(ctx)
		fmt.Println("places:", list, err)
	}
	if *probe {
		tryMoves(ctx, d, c)
		return
	}
	if !*turn || ctl.Move == nil {
		return
	}
	for _, v := range []struct {
		to        string
		pan, tilt float64
	}{{"right", 0.5, 0}, {"left", -0.5, 0}, {"up", 0, 0.5}, {"down", 0, -0.5}} {
		fmt.Println("turning", v.to)
		if err := ctl.Move.Move(ctx, v.pan, v.tilt, 1500*time.Millisecond); err != nil {
			fmt.Println("  ", err)
		}
		time.Sleep(4 * time.Second)
	}
}

// trim shortens a SOAP body for readable logging.
func trim(b []byte) string {
	s := strings.TrimSpace(string(b))
	// The envelope starts with a long list of namespaces that says nothing.
	if i := strings.Index(s, "Body>"); i >= 0 {
		s = s[i+len("Body>"):]
	}
	if len(s) > 3000 {
		s = s[:3000] + "…"
	}
	return s
}
