package camera_test

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/camera/cameratest"
)

func TestDrivers(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.mp4"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("phone", func(t *testing.T) { cameratest.Driver(t, camera.Phone{}, []camera.Config{{}, nil}, nil) })
	t.Run("rtsp", func(t *testing.T) {
		var bad []camera.Config
		for _, u := range []string{"", "exec:rm", "http://cam/", "rtsp://", "rtsp://cam/a#exec:x", "rtsp://cam/a\nexec:x", "ffmpeg:rtsp://cam/", "/etc/passwd"} {
			bad = append(bad, camera.Config{"url": u})
		}
		cameratest.Driver(t, camera.RTSP{}, []camera.Config{{"url": " rtsp://user:pass@10.0.0.5:554/stream1 "}, {"url": "rtsps://cam.local/x?channel=1"}}, append(bad, nil))
	})
	t.Run("file", func(t *testing.T) {
		cameratest.Driver(t, camera.File{Dir: dir}, []camera.Config{{"url": "a.mp4"}}, []camera.Config{{"url": "b.mp4"}, {"url": "../a.mp4"}, {"url": filepath.Join(dir, "a.mp4")}, nil})
	})
	t.Run("sim", func(t *testing.T) { cameratest.Driver(t, cameratest.NewSim(), []camera.Config{{}}, nil) })
}

func TestRegistry(t *testing.T) {
	r := camera.NewRegistry(camera.Phone{}, camera.RTSP{}, camera.File{})
	if list := r.Offered(); len(list) != 2 || list[0].Kind != "browser" || list[1].Kind != "rtsp" {
		t.Errorf("without a folder there are no test films: %+v", list)
	}
	if _, err := r.Get("fax"); err != camera.ErrKind {
		t.Error(err)
	}
	if i := r.Info("fax"); i.Kind != "fax" || i.Icon != camera.IconCamera || i.Publishes {
		t.Errorf("%+v", i)
	}
	defer func() {
		if recover() == nil {
			t.Error("two drivers for one kind")
		}
	}()
	camera.NewRegistry(camera.RTSP{}, cameratest.NewSim())
}

func TestSimTurnsAndStopsByItself(t *testing.T) {
	now := time.Unix(0, 0)
	s := cameratest.NewSim()
	s.Now = func() time.Time { return now }
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.001 }
	if _, _, ok := s.See(60, 0); ok {
		t.Error("60 degrees to the right is out of the picture")
	}
	_ = s.Move(t.Context(), 1, 0, time.Second)
	now = now.Add(10 * time.Second) // it ends after one second and 60 degrees
	if x, y, ok := s.See(60, 0); !ok || !near(x, 0.5) || !near(y, 0.5) {
		t.Errorf("%v %v %v", x, y, ok)
	}
	_ = s.Zoom(t.Context(), 2)
	if x, _, _ := s.See(82.5, 0); !near(x, 1) {
		t.Errorf("zoomed in, a quarter of the width is the edge: %v", x)
	}
	_ = s.Move(t.Context(), 1, 1, time.Minute)
	now = now.Add(time.Minute)
	if x, y, _ := s.See(170, 45); !near(x, 0.5) || !near(y, 0.5) {
		t.Errorf("the camera turned past its end: %v %v", x, y)
	}
}
