package camera_test

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/camera/cameratest"
)

func serve(t *testing.T, o *cameratest.Onvif) (host string, port int) {
	t.Helper()
	if o.Sim == nil {
		o.Sim = cameratest.NewSim()
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port = l.Addr().(*net.TCPAddr).Port
	s := httptest.NewUnstartedServer(o.WithPort(":" + strconv.Itoa(port)))
	s.Listener.Close()
	s.Listener = l
	s.Start()
	t.Cleanup(s.Close)
	return "127.0.0.1", port
}

func TestONVIF(t *testing.T) {
	const user, password = "kimi & co", `p#a/s@s <"ä`
	host, port := serve(t, &cameratest.Onvif{User: user, Password: password, Clock: -40 * 24 * time.Hour})
	other := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(other.Close)
	at := net.JoinHostPort(host, strconv.Itoa(port))
	good := []camera.Config{{"host": host, "user": user, "password": password}, {"host": " " + at + " ", "user": " " + user, "password": password}}
	bad := []camera.Config{{}, {"host": "http://" + host}, {"host": host + "/x"}, {"host": "a@" + host}, {"host": host + ":99999"},
		{"host": at, "user": user, "password": "wrong"}, {"host": at}, {"host": strings.TrimPrefix(other.URL, "http://")}, {"host": host + ":1"}}
	for _, d := range []camera.Controllable{camera.ONVIF{Ports: []int{1, port}}, camera.C230{ONVIF: camera.ONVIF{Ports: []int{port}}}} {
		t.Run(d.Info().Kind, func(t *testing.T) { cameratest.Driver(t, d, good, bad) })
	}

	d := camera.ONVIF{Ports: []int{port}}
	c, err := d.Check(t.Context(), good[0])
	if err != nil {
		t.Fatal(err)
	}
	src, err := d.Source(c)
	if want := "rtsp://kimi%20&%20co:p%23a%2Fs%40s%20%3C%22%C3%A4@127.0.0.1:554/big?a=1&b=2"; err != nil || src.RTSP != want {
		t.Errorf("%v %v", src, err)
	}
	for want, c := range map[camera.Invalid]camera.Config{
		camera.ErrBadHost: bad[1], camera.ErrLogin: bad[5], camera.ErrUnreachable: bad[8],
	} {
		if _, err := d.Check(t.Context(), c); !errors.Is(err, want) {
			t.Errorf("%v: %v instead of %v", c["host"], err, want)
		}
	}
}

func TestONVIFWithoutMotorOrPicture(t *testing.T) {
	host, port := serve(t, &cameratest.Onvif{Fixed: true})
	d := camera.ONVIF{Ports: []int{port}}
	ctl, err := d.Control(t.Context(), camera.Camera{Config: camera.Config{"host": host}})
	if err != nil || ctl != (camera.Control{}) {
		t.Errorf("%+v %v", ctl, err)
	}
	c, err := d.Check(t.Context(), camera.Config{"host": host})
	if can, ok := d.Can(c); err != nil || !ok || can != (camera.Can{}) {
		t.Errorf("%+v %v %v", can, ok, err)
	}
	// Cameras from before Doggofon remembered it have to be asked.
	if _, ok := d.Can(camera.Config{"host": host}); ok {
		t.Error("knows what nobody asked")
	}
	host, port = serve(t, &cameratest.Onvif{Codec: "H265"})
	if _, err := (camera.ONVIF{Ports: []int{port}}).Check(t.Context(), camera.Config{"host": host}); !errors.Is(err, camera.ErrNoStream) {
		t.Error(err)
	}
}

// A camera that ignores the time limit must not go on turning, and a new movement must not be
// ended by the time limit of the one before.
func TestONVIFStopsTheCamera(t *testing.T) {
	cam := &cameratest.Onvif{Endless: true}
	host, port := serve(t, cam)
	ctl, err := (camera.ONVIF{Ports: []int{port}}).Control(t.Context(), camera.Camera{Config: camera.Config{"host": host}})
	if err != nil || ctl.Move == nil || ctl.Presets == nil || ctl.Zoom != nil {
		t.Fatalf("%+v %v", ctl, err)
	}
	stops := func() (n int) {
		for _, c := range cam.Calls() {
			if c == "Stop" {
				n++
			}
		}
		return n
	}
	_ = ctl.Move.Move(t.Context(), 1, 0, 150*time.Millisecond)
	_ = ctl.Move.Move(t.Context(), -1, 0, 600*time.Millisecond)
	time.Sleep(350 * time.Millisecond)
	if n := stops(); n != 0 {
		t.Errorf("the first movement ended the second: %d", n)
	}
	time.Sleep(500 * time.Millisecond)
	x, _, _ := cam.See(0, 0)
	time.Sleep(100 * time.Millisecond)
	if y, _, _ := cam.See(0, 0); stops() != 1 || x != y {
		t.Errorf("still turning: %v %v, %d stops", x, y, stops())
	}
	_ = ctl.Move.Move(t.Context(), 1, 0, 100*time.Millisecond)
	if err := ctl.Presets.GoTo(t.Context(), "2"); err != nil {
		t.Error(err)
	}
	time.Sleep(200 * time.Millisecond)
	if x, y, _ := cam.See(-80, -10); x != 0.5 || y != 0.5 || stops() != 1 {
		t.Errorf("not at the preset: %v %v", x, y)
	}
	list, _ := ctl.Presets.List(t.Context())
	if !slices.Contains(list, camera.Preset{ID: "3", Name: "3"}) {
		t.Errorf("a place without a name: %v", list)
	}
}
