package furbo

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tyesty/doggofon/internal/camera"
	"github.com/tyesty/doggofon/internal/camera/cameratest"
)

// The test program plays the link when it is started with these arguments.
func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == "fake-link" {
		fakeLink(os.Args[2])
		return
	}
	os.Exit(m.Run())
}

func fakeLink(mode string) {
	in := bufio.NewScanner(os.Stdin)
	var lines []string
	for len(lines) < 5 && in.Scan() {
		lines = append(lines, in.Text())
	}
	if strings.Join(lines, "|") != "library|UID1|acc|access|devtoken" || len(os.Environ()) > 0 {
		println("input 0")
		os.Exit(1)
	}
	switch mode {
	case "refuse":
		println("something with a secret")
		println("start -20009")
		println("more secrets")
		os.Exit(1)
	case "silent":
		time.Sleep(time.Minute)
	case "treats", "no treats", "mute":
		say := func(kind byte, data ...byte) {
			b := binary.BigEndian.AppendUint64([]byte{kind}, uint64(time.Now().UnixMilli()))
			os.Stdout.Write(append(binary.BigEndian.AppendUint32(b, uint32(len(data))), data...))
		}
		say('V', 0, 0, 1, 0x67)
		for b := make([]byte, 1); ; {
			if n, err := os.Stdin.Read(b); n == 0 || err != nil {
				return
			}
			if mode == "treats" {
				say('T', 0)
			} else if mode == "no treats" {
				say('T', 1)
			}
		}
	default:
		raw, err := os.ReadFile(mode)
		if err != nil {
			os.Exit(1)
		}
		os.Stdout.Write(raw)
	}
}

// furboCloud plays Furbo's service.
type furboCloud struct {
	password      string // as first seen
	token         string
	logins, codes int
	model         string
	needCode      bool
	refuse        int
}

func (f *furboCloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	_ = json.NewDecoder(r.Body).Decode(&in)
	say := func(status int, v map[string]any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	if f.refuse != 0 {
		say(400, map[string]any{"Code": f.refuse, "Message": "secret"})
		return
	}
	switch r.URL.Path {
	case "/v5/account/read/login":
		f.logins++
		if in["Email"] != "me@example.com" {
			say(400, map[string]any{"Code": 12002})
		} else if f.needCode && in["MfaAuthCode"] != "proof" {
			say(400, map[string]any{"Code": 12101, "AccountId": "acc", "MfaAuthCodeCandidate": "cand1"})
		} else {
			f.token = "token" + strconv.Itoa(f.logins)
			say(200, map[string]any{"AccountId": "acc", "CognitoToken": f.token})
		}
	case "/v4/account/mfa/login/send-code":
		f.codes++
		say(200, map[string]any{"MfaAuthCodeCandidate": "cand2"})
	case "/v4/account/mfa/verify":
		if in["MfaAuthCodeCandidate"] != "cand2" || in["Code"] != "1234" {
			say(400, map[string]any{"Code": 12102})
			return
		}
		say(200, map[string]any{"MfaAuthCode": "proof"})
	case "/v2/account/acc/device":
		if in["CognitoToken"] != f.token {
			say(400, map[string]any{"Code": 12002})
			return
		}
		say(200, map[string]any{"DeviceList": []map[string]any{{"Id": "dev", "ProductId": f.model, "P2PUuid": "UID1", "P2PAccessToken": "access", "DeviceToken": "devtoken"}}})
	default:
		say(404, map[string]any{})
	}
}

func setup(t *testing.T, f *furboCloud, mode string) *Driver {
	t.Helper()
	if f.model == "" {
		f.model = "FB002"
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	d := New([]string{os.Args[0], "fake-link", mode}, keys)
	d.cloud.base = srv.URL
	return d
}

// keys are made up; the real ones are not part of Doggofon.
var keys = func() Keys {
	k, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		panic(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		panic(err)
	}
	return Keys{Login: "Basic app", Password: base64.StdEncoding.EncodeToString(der), Library: "library"}
}()

var entered = camera.Config{"email": " Me@Example.com", "password": "geheim"}

func TestDriver(t *testing.T) {
	d := setup(t, &furboCloud{}, "refuse")
	cameratest.Driver(t, d, []camera.Config{entered}, []camera.Config{
		{}, {"email": "me", "password": "x"}, {"email": "me@example.com"}, {"email": "other@example.com", "password": "x"},
		{"email": "me@example.com", "password": strings.Repeat("x", 500)},
	})
	if !New(nil, keys).Info().Hidden || !New([]string{"link"}, Keys{Login: "a", Password: "b"}).Info().Hidden {
		t.Error("offered without the link or a key")
	}
}

func TestCodeFromTheMail(t *testing.T) {
	f := &furboCloud{needCode: true}
	d := setup(t, f, "refuse")
	var ask camera.Ask
	if _, err := d.Check(t.Context(), entered); !errors.As(err, &ask) || ask != "code" {
		t.Fatalf("%v instead of asking for the code", err)
	}
	with := func(code string) (camera.Config, error) {
		c := maps.Clone(entered)
		c["code"] = code
		return d.Check(t.Context(), c)
	}
	if _, err := with("9999"); !errors.Is(err, camera.Invalid("bad_code")) {
		t.Fatal(err)
	}
	c, err := with(" 1234 ")
	if err != nil {
		t.Fatal(err)
	}
	if f.codes != 1 || c["proof"] != "proof" || c["device"] != "dev" {
		t.Errorf("%d codes, proof %q, device %q", f.codes, c["proof"], c["device"])
	}
	for k, v := range c {
		if strings.Contains(v, "geheim") {
			t.Errorf("the password is readable in %s", k)
		}
	}
	// The code was used up: another try starts from the beginning.
	if _, err := with("1234"); !errors.As(err, &ask) {
		t.Error(err)
	}
}

func TestExplains(t *testing.T) {
	for code, want := range map[int]camera.Invalid{80001: "furbo_too_many", 80002: "furbo_too_many", 5: "furbo_unreachable", 12002: "furbo_refused"} {
		if _, err := setup(t, &furboCloud{refuse: code}, "").Check(t.Context(), entered); !errors.Is(err, want) {
			t.Errorf("%d: %v", code, err)
		}
	}
	if _, err := setup(t, &furboCloud{model: "FB0030"}, "").Check(t.Context(), entered); !errors.Is(err, camera.Invalid("furbo_model")) {
		t.Error(err)
	}
}

func TestSignsInAgainOnce(t *testing.T) {
	f := &furboCloud{needCode: true, token: "newer"}
	d := setup(t, f, "refuse")
	saved := 0
	d.Save = func(id string, c camera.Config) error {
		saved++
		if id != "cam" || c["token"] != "token1" || c["proof"] != "proof" {
			t.Errorf("saved %s", id)
		}
		return nil
	}
	cam := camera.Camera{ID: "cam", Config: camera.Config{"email": "me@example.com", "secret": "x", "client": "c", "proof": "proof", "account": "acc", "token": "old", "device": "dev"}}
	for range 2 {
		clear(d.absent)
		err := d.Stream(t.Context(), cam, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "start -20009") || strings.Contains(err.Error(), "secret") {
			t.Error(err)
		}
	}
	if f.logins != 1 || saved != 1 || cam.Config["token"] != "old" {
		t.Errorf("%d sign-ins, saved %d times", f.logins, saved)
	}
	// When Furbo refuses, Doggofon does not keep trying: the account would be locked.
	f.token, cam.Config["proof"] = "newest", "worn out"
	d.renewed["cam"]["proof"] = "worn out"
	for range 3 {
		clear(d.absent)
		if err := d.Stream(t.Context(), cam, io.Discard); err == nil {
			t.Error("streamed without a sign-in")
		}
	}
	if f.logins != 2 || f.codes != 0 {
		t.Errorf("%d sign-ins, %d mails", f.logins, f.codes)
	}
}

func ready(d *Driver) camera.Camera {
	c, err := d.Check(context.Background(), entered)
	if err != nil {
		panic(err)
	}
	return camera.Camera{ID: "cam", Config: c}
}

func TestEndsWhenNothingComes(t *testing.T) {
	d := setup(t, &furboCloud{}, "silent")
	d.silence = 200 * time.Millisecond
	cam := ready(d)
	start := time.Now()
	if err := d.Stream(t.Context(), cam, io.Discard); err == nil || !strings.Contains(err.Error(), "nothing comes") || time.Since(start) > 3*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := d.Stream(ctx, cam, io.Discard); err == nil {
		t.Error("no error when the viewer left")
	}
}

// recording makes what the camera sends: pictures at 15 fps, sound in bursts.
func recording(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) []byte {
		out, err := exec.Command("ffmpeg", append([]string{"-v", "error"}, args...)...).Output()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	h264 := run("-f", "lavfi", "-i", "testsrc2=s=320x180:r=15:d=6", "-c:v", "libx264", "-g", "15", "-bf", "0", "-pix_fmt", "yuv420p", "-x264-params", "aud=1:repeat-headers=1", "-f", "h264", "-")
	aac := run("-f", "lavfi", "-i", "sine=f=500:r=16000:d=6", "-c:a", "aac", "-b:a", "16k", "-f", "adts", "-")
	var out bytes.Buffer
	put := func(kind byte, ms int, data []byte) {
		out.WriteByte(kind)
		_ = binary.Write(&out, binary.BigEndian, uint64(777000+ms))
		_ = binary.Write(&out, binary.BigEndian, uint32(len(data)))
		out.Write(data)
	}
	var sound [][]byte
	for len(aac) > 7 {
		n := int(aac[3]&3)<<11 | int(aac[4])<<3 | int(aac[5])>>5
		sound, aac = append(sound, aac[:n]), aac[n:]
	}
	delimiter := []byte{0, 0, 0, 1, 9}
	pictures := bytes.Split(h264, delimiter)[1:]
	put('A', 0, sound[0])
	put('V', 5, []byte{0, 0, 0, 1, 0x41, 1}) // a picture that nobody can decode yet
	sent := 1
	for i, p := range pictures {
		ms := i*1000/15 + 10
		put('V', ms, append(bytes.Clone(delimiter), p...))
		for i%4 == 3 && sent < len(sound) && sent*aacMS < ms {
			put('A', ms, sound[sent])
			sent++
		}
	}
	path := filepath.Join(dir, "frames")
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStreamCanBePlayed(t *testing.T) {
	d := setup(t, &furboCloud{}, recording(t))
	var out bytes.Buffer
	if err := d.Stream(t.Context(), ready(d), &out); err == nil {
		t.Error("no error when the camera is gone")
	}
	if out.Len()%packet != 0 {
		t.Errorf("%d bytes are no whole packets", out.Len())
	}
	file := filepath.Join(t.TempDir(), "a.ts")
	if err := os.WriteFile(file, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	// ffmpeg decodes everything and must not find a single fault.
	fault, err := exec.Command("ffmpeg", "-v", "warning", "-xerror", "-i", file, "-f", "null", "-").CombinedOutput()
	if err != nil || len(fault) > 0 {
		t.Errorf("%v: %s", err, fault)
	}
	for kind, want := range map[string][2]float64{"v": {88, 0.08}, "a": {80, 0.4}} {
		raw, err := exec.Command("ffprobe", "-v", "error", "-select_streams", kind, "-show_entries", "packet=pts_time", "-of", "csv=p=0", file).Output()
		if err != nil {
			t.Fatal(err)
		}
		times := strings.Fields(strings.ReplaceAll(string(raw), ",", " "))
		last, gap := -1.0, 0.0
		for _, s := range times {
			v, err := strconv.ParseFloat(s, 64)
			if err != nil || v <= last {
				t.Fatalf("%s: time %q after %v", kind, s, last)
			}
			if last >= 0 {
				gap = max(gap, v-last)
			}
			last = v
		}
		if float64(len(times)) < want[0] || gap > want[1] {
			t.Errorf("%s: %d pieces, longest gap %.3f s", kind, len(times), gap)
		}
	}
}

func FuzzMuxer(f *testing.F) {
	for _, n := range []int{1, 157, 158, 159, 162, 163, 164, 169, 170, 171, 184, 400} {
		f.Add(n, true)
		f.Add(n, false)
	}
	f.Fuzz(func(t *testing.T, n int, video bool) {
		var out bytes.Buffer
		if err := newMuxer(&out).frame(video, make([]byte, max(0, n%5000)), 40); err != nil {
			t.Fatal(err)
		}
		for b := out.Bytes(); len(b) > 0; b = b[packet:] {
			if len(b) < packet || b[0] != 0x47 {
				t.Fatalf("broken packet, %d left", len(b))
			}
		}
	})
}

func TestStartsWithPictureAndSound(t *testing.T) {
	sps := []byte{0, 0, 0, 1, 0x67, 1}
	var in bytes.Buffer
	put := func(kind byte, ms int) {
		in.WriteByte(kind)
		_ = binary.Write(&in, binary.BigEndian, uint64(ms))
		_ = binary.Write(&in, binary.BigEndian, uint32(len(sps)))
		in.Write(sps)
	}
	written := func() int {
		var out bytes.Buffer
		_ = relay(bytes.NewReader(in.Bytes()), &out, func(bool) {}, nil)
		return out.Len()
	}
	put('V', 0)
	for ms := 64; ms < 8000; ms += 64 {
		put('A', ms)
	}
	if n := written(); n > 0 {
		t.Errorf("%d bytes before the picture moves", n)
	}
	put('V', 8000)
	put('V', 8066)
	if written() == 0 {
		t.Error("never started")
	}
	in.Reset()
	for ms := 0; ms <= 6000; ms += 66 {
		if put('V', ms); ms < 4900 && written() > 0 {
			t.Fatal("did not wait for sound")
		}
	}
	if written() == 0 {
		t.Error("a camera without sound never starts")
	}
}

func TestTreat(t *testing.T) {
	for mode, want := range map[string]error{"treats": nil, "no treats": camera.ErrRefused, "mute": camera.ErrUnsure} {
		d := setup(t, &furboCloud{}, mode)
		d.answer = 300 * time.Millisecond
		cam := ready(d)
		if err := d.Treat(t.Context(), cam); !errors.Is(err, camera.Invalid("camera_unreachable")) {
			t.Errorf("without a connection: %v", err)
		}
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan error)
		go func() { done <- d.Stream(ctx, cam, io.Discard) }()
		for range 100 {
			d.mu.Lock()
			l := d.links["cam"]
			d.mu.Unlock()
			if l != nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		for range 2 {
			if err := d.Treat(t.Context(), cam); !errors.Is(err, want) {
				t.Errorf("%s: %v", mode, err)
			}
		}
		stop()
		<-done
		if err := d.Treat(t.Context(), cam); err == nil {
			t.Error("a treat after the end")
		}
	}
}
