package camera

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // demanded by ONVIF
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ONVIF is a network camera that speaks the common standard: Doggofon finds the stream by itself and
// can turn the camera. Drivers of single models embed it and change what is special about them.
type ONVIF struct {
	// Ports are tried in this order when none was entered.
	Ports []int
}

// What can go wrong when a camera is added.
const (
	ErrBadHost     = Invalid("bad_host")
	ErrUnreachable = Invalid("camera_unreachable")
	ErrLogin       = Invalid("camera_login")
	ErrNoStream    = Invalid("camera_no_stream")
)

// NewONVIF knows the ports that are common among manufacturers.
func NewONVIF() ONVIF { return ONVIF{Ports: []int{80, 2020, 8000, 8080, 8899}} }

func (ONVIF) Info() Info {
	return Info{Kind: "onvif", Icon: IconCamera, Fields: onvifFields("192.168.1.20")}
}

func onvifFields(host string) []Field {
	return []Field{{Key: "host", Type: Text, Placeholder: host, Help: true}, {Key: "user", Type: Text, Help: true}, {Key: "password", Type: Secret}}
}

// Check signs in and remembers the port and the stream, so filming works without asking again.
func (o ONVIF) Check(ctx context.Context, c Config) (Config, error) {
	d, err := o.dial(ctx, c)
	if err != nil {
		return nil, err
	}
	stream, err := d.stream(ctx)
	if err != nil {
		return nil, err
	}
	out := Config{"host": d.host, "port": d.port, "user": d.user, "password": d.password, "stream": stream}
	// A camera whose motor says nothing now can still film; it is asked again later.
	if a, err := d.abilities(ctx); err == nil {
		out["turns"], out["places"] = strconv.FormatBool(a.Turns), strconv.FormatBool(a.Turns && a.Presets > 0)
	}
	return out, nil
}

// Can is what the camera said when it was added.
func (ONVIF) Can(c Config) (Can, bool) {
	return Can{Move: c["turns"] == "true", Places: c["places"] == "true"}, c["turns"] != ""
}

func (ONVIF) Source(c Config) (Source, error) {
	u, err := url.Parse(c["stream"])
	if err != nil {
		return Source{}, ErrNoStream
	}
	if c["user"] != "" {
		u.User = url.UserPassword(c["user"], c["password"])
	}
	if err := CheckURL(u.String()); err != nil {
		return Source{}, err
	}
	return Source{RTSP: u.String()}, nil
}

// Control turns the camera if it has a motor. ONVIF does not tell by which factor a camera
// zooms, so only the driver of a model can offer that.
func (o ONVIF) Control(ctx context.Context, c Camera) (Control, error) {
	d, err := o.dial(ctx, c.Config)
	if err != nil {
		return Control{}, err
	}
	a, err := d.abilities(ctx)
	if err != nil || !a.Turns {
		return Control{}, err
	}
	p := &ptz{device: d, profile: a.profile}
	ctl := Control{Move: p}
	if a.Presets > 0 {
		ctl.Presets = p
	}
	return ctl, nil
}

// Abilities is what a camera says about its motor.
type Abilities struct {
	Turns, Zooms bool
	// Presets is how many places it can store.
	Presets int
	profile string
}

// Abilities asks a camera, to get to know a new model.
func (o ONVIF) Abilities(ctx context.Context, c Config) (Abilities, error) {
	d, err := o.dial(ctx, c)
	if err != nil {
		return Abilities{}, err
	}
	return d.abilities(ctx)
}

// Ask sends one command to the motor, to find out which spelling a new model understands.
// {profile} in the body becomes the token of the profile; action may be empty.
func (o ONVIF) Ask(ctx context.Context, c Config, action, body string) error {
	d, err := o.dial(ctx, c)
	if err != nil {
		return err
	}
	a, err := d.abilities(ctx)
	if err != nil {
		return err
	}
	d.action = action
	return d.call(ctx, d.ptz, strings.ReplaceAll(body, "{profile}", escape(a.profile)), true, nil)
}

// device is a connection to one camera.
type device struct {
	action                     string // sent with the content type, if any
	host, port, user, password string
	skew                       time.Duration
	media, ptz                 string
}

const (
	nsDevice = "http://www.onvif.org/ver10/device/wsdl"
	nsMedia  = "http://www.onvif.org/ver10/media/wsdl"
	nsPTZ    = "http://www.onvif.org/ver20/ptz/wsdl"
)

// splitHost takes what somebody may type: a name or an address, with or without a port.
func splitHost(raw string) (host, port string, err error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse("http://" + raw)
	if err != nil || u.Hostname() == "" || u.Host != raw || strings.ContainsAny(raw, " \t\r\n%") {
		return "", "", ErrBadHost
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "", "", ErrBadHost
		}
	}
	return u.Hostname(), u.Port(), nil
}

func (o ONVIF) dial(ctx context.Context, c Config) (*device, error) {
	host, port, err := splitHost(c["host"])
	if err != nil {
		return nil, err
	}
	if port == "" {
		port = c["port"]
	}
	ports := []string{port}
	if port == "" {
		ports = ports[:0]
		for _, p := range o.Ports {
			ports = append(ports, strconv.Itoa(p))
		}
	}
	for _, p := range ports {
		d := &device{host: host, port: p, user: strings.TrimSpace(c["user"]), password: c["password"]}
		if !d.hello(ctx) {
			continue
		}
		return d, d.services(ctx)
	}
	return nil, ErrUnreachable
}

// hello asks for the time, which needs no password. The camera refuses a sign-in whose time is
// far from its own, and cameras without internet are often wrong.
func (d *device) hello(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var out struct {
		UTC struct {
			Date struct{ Year, Month, Day int }
			Time struct{ Hour, Minute, Second int }
		} `xml:"Body>GetSystemDateAndTimeResponse>SystemDateAndTime>UTCDateTime"`
	}
	err := d.call(ctx, "/onvif/device_service", `<GetSystemDateAndTime xmlns="`+nsDevice+`"/>`, false, &out)
	if t := out.UTC; err == nil && t.Date.Year > 0 {
		d.skew = time.Until(time.Date(t.Date.Year, time.Month(t.Date.Month), t.Date.Day, t.Time.Hour, t.Time.Minute, t.Time.Second, 0, time.UTC))
	}
	var f *fault
	return err == nil || errors.As(err, &f)
}

func (d *device) services(ctx context.Context) error {
	var out struct {
		Media string `xml:"Body>GetCapabilitiesResponse>Capabilities>Media>XAddr"`
		PTZ   string `xml:"Body>GetCapabilitiesResponse>Capabilities>PTZ>XAddr"`
	}
	if err := d.call(ctx, "/onvif/device_service", `<GetCapabilities xmlns="`+nsDevice+`"><Category>All</Category></GetCapabilities>`, true, &out); err != nil {
		return err
	}
	if d.media, d.ptz = out.Media, out.PTZ; d.media == "" {
		return ErrNoStream
	}
	return nil
}

type profile struct {
	Token string `xml:"token,attr"`
	Video struct {
		Encoding   string
		Resolution struct{ Width, Height int }
	} `xml:"VideoEncoderConfiguration"`
	PTZ *struct{ NodeToken string } `xml:"PTZConfiguration"`
}

func (d *device) profiles(ctx context.Context) ([]profile, error) {
	var out struct {
		List []profile `xml:"Body>GetProfilesResponse>Profiles"`
	}
	err := d.call(ctx, d.media, `<GetProfiles xmlns="`+nsMedia+`"/>`, true, &out)
	return out.List, err
}

// stream finds the best picture that browsers and phones can show.
func (d *device) stream(ctx context.Context) (string, error) {
	list, err := d.profiles(ctx)
	if err != nil {
		return "", err
	}
	best, most := "", 0
	for _, p := range list {
		if n := p.Video.Resolution.Width * p.Video.Resolution.Height; p.Video.Encoding == "H264" && n > most {
			best, most = p.Token, n
		}
	}
	if best == "" {
		return "", ErrNoStream
	}
	var out struct {
		URI string `xml:"Body>GetStreamUriResponse>MediaUri>Uri"`
	}
	err = d.call(ctx, d.media, `<GetStreamUri xmlns="`+nsMedia+`"><StreamSetup><Stream xmlns="http://www.onvif.org/ver10/schema">RTP-Unicast</Stream>`+
		`<Transport xmlns="http://www.onvif.org/ver10/schema"><Protocol>RTSP</Protocol></Transport></StreamSetup><ProfileToken>`+escape(best)+`</ProfileToken></GetStreamUri>`, true, &out)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(strings.TrimSpace(out.URI))
	if err != nil {
		return "", ErrNoStream
	}
	// The host somebody entered is the one that works from here; cameras often name another one.
	u.User, u.Host = nil, hostPort(d.host, u.Port())
	if CheckURL(u.String()) != nil {
		return "", ErrNoStream
	}
	return u.String(), nil
}

func (d *device) abilities(ctx context.Context) (Abilities, error) {
	if d.ptz == "" {
		return Abilities{}, nil
	}
	list, err := d.profiles(ctx)
	if err != nil {
		return Abilities{}, err
	}
	for _, p := range list {
		if p.PTZ == nil {
			continue
		}
		var out struct {
			Nodes []struct {
				Token   string `xml:"token,attr"`
				Presets int    `xml:"MaximumNumberOfPresets"`
				Spaces  struct {
					Turn []struct{} `xml:"ContinuousPanTiltVelocitySpace"`
					Zoom []struct{} `xml:"ContinuousZoomVelocitySpace"`
					To   []struct{} `xml:"AbsoluteZoomPositionSpace"`
				} `xml:"SupportedPTZSpaces"`
			} `xml:"Body>GetNodesResponse>PTZNode"`
		}
		if err := d.call(ctx, d.ptz, `<GetNodes xmlns="`+nsPTZ+`"/>`, true, &out); err != nil {
			return Abilities{}, err
		}
		for _, n := range out.Nodes {
			if n.Token == p.PTZ.NodeToken {
				return Abilities{Turns: len(n.Spaces.Turn) > 0, Zooms: len(n.Spaces.Zoom)+len(n.Spaces.To) > 0, Presets: n.Presets, profile: p.Token}, nil
			}
		}
	}
	return Abilities{}, nil
}

// ptz turns one camera.
type ptz struct {
	*device
	profile string

	mu   sync.Mutex
	stop *time.Timer
}

// Move also stops the camera itself: some ignore the time they are given, and the Tapo C230 only
// understands whole seconds. The time it is given is therefore rounded up and only matters when
// Doggofon cannot stop it any more.
func (p *ptz) Move(ctx context.Context, pan, tilt float64, d time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.disarm()
	err := p.call(ctx, p.ptz, fmt.Sprintf(`<ContinuousMove xmlns="%s"><ProfileToken>%s</ProfileToken><Velocity><PanTilt xmlns="http://www.onvif.org/ver10/schema" x="%.3f" y="%.3f"/></Velocity><Timeout>PT%dS</Timeout></ContinuousMove>`,
		nsPTZ, escape(p.profile), speed(pan), speed(tilt), int(max(math.Ceil(d.Seconds()), 1))), true, nil)
	// Also after an error: the camera may have understood.
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.stop != t {
			return // replaced meanwhile
		}
		p.stop = nil
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = p.halt(ctx)
	})
	p.stop = t
	return err
}

func (p *ptz) Stop(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.disarm()
	return p.halt(ctx)
}

func (p *ptz) disarm() {
	if p.stop != nil {
		p.stop.Stop()
		p.stop = nil
	}
}

func (p *ptz) halt(ctx context.Context) error {
	return p.call(ctx, p.ptz, `<Stop xmlns="`+nsPTZ+`"><ProfileToken>`+escape(p.profile)+`</ProfileToken><PanTilt>true</PanTilt><Zoom>false</Zoom></Stop>`, true, nil)
}

func (p *ptz) List(ctx context.Context) ([]Preset, error) {
	var out struct {
		List []struct {
			Token string `xml:"token,attr"`
			Name  string
		} `xml:"Body>GetPresetsResponse>Preset"`
	}
	if err := p.call(ctx, p.ptz, `<GetPresets xmlns="`+nsPTZ+`"><ProfileToken>`+escape(p.profile)+`</ProfileToken></GetPresets>`, true, &out); err != nil {
		return nil, err
	}
	list := []Preset{}
	for _, v := range out.List {
		if v.Token == "" {
			continue
		}
		if v.Name == "" {
			v.Name = v.Token
		}
		list = append(list, Preset{v.Token, v.Name})
	}
	return list, nil
}

func (p *ptz) GoTo(ctx context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.disarm() // a late stop would end the way there
	return p.call(ctx, p.ptz, `<GotoPreset xmlns="`+nsPTZ+`"><ProfileToken>`+escape(p.profile)+`</ProfileToken><PresetToken>`+escape(id)+`</PresetToken></GotoPreset>`, true, nil)
}

func (p *ptz) Save(ctx context.Context, name string) error {
	return p.call(ctx, p.ptz, `<SetPreset xmlns="`+nsPTZ+`"><ProfileToken>`+escape(p.profile)+`</ProfileToken><PresetName>`+escape(name)+`</PresetName></SetPreset>`, true, nil)
}

func (p *ptz) Remove(ctx context.Context, id string) error {
	return p.call(ctx, p.ptz, `<RemovePreset xmlns="`+nsPTZ+`"><ProfileToken>`+escape(p.profile)+`</ProfileToken><PresetToken>`+escape(id)+`</PresetToken></RemovePreset>`, true, nil)
}

// fault is an answer that says no.
type fault struct{ reason string }

func (f *fault) Error() string { return "camera: " + f.reason }

func (f *fault) Is(err error) bool { return err == ErrRefused }

// ErrRefused means that the camera understood a command and did not want it, for example because
// it cannot store any more places.
var ErrRefused = errors.New("the camera refused")

var onvifClient = &http.Client{
	Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext, MaxIdleConnsPerHost: 1, IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// onvifTrace, when set, sees every SOAP exchange. The onvifcheck command uses it to get to know a
// new model; it is nil in normal use.
var onvifTrace func(path string, status int, request, response []byte)

// SetTrace installs a tracer for the SOAP calls, for onvifcheck and tests. Pass nil to remove it.
func SetTrace(f func(path string, status int, request, response []byte)) { onvifTrace = f }

// call sends one SOAP request. addr is a path or the address the camera gave, of which the host
// is not used.
func (d *device) call(ctx context.Context, addr, body string, signed bool, out any) error {
	u, err := url.Parse(addr)
	if err != nil {
		return err
	}
	port := d.port
	if u.Scheme == "http" && u.Host != "" {
		if port = u.Port(); port == "" {
			port = "80"
		}
	}
	head := ""
	if signed && d.user != "" {
		if head, err = d.sign(time.Now()); err != nil {
			return err
		}
	}
	msg := `<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Header>` + head + `</s:Header><s:Body>` + body + `</s:Body></s:Envelope>`
	to := url.URL{Scheme: "http", Host: hostPort(d.host, port), Path: u.Path, RawQuery: u.RawQuery}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to.String(), strings.NewReader(msg))
	if err != nil {
		return err
	}
	kind := "application/soap+xml; charset=utf-8"
	if d.action != "" {
		kind += `; action="` + d.action + `"`
	}
	req.Header.Set("Content-Type", kind)
	res, err := onvifClient.Do(req)
	if err != nil {
		if onvifTrace != nil {
			onvifTrace(u.Path, -1, []byte(body), []byte(err.Error()))
		}
		return ErrUnreachable
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		if onvifTrace != nil {
			onvifTrace(u.Path, -1, []byte(body), []byte(err.Error()))
		}
		return ErrUnreachable
	}
	if onvifTrace != nil {
		onvifTrace(u.Path, res.StatusCode, []byte(body), data)
	}
	var env struct {
		XMLName xml.Name `xml:"Envelope"`
		Fault   *struct {
			Codes []string `xml:"Code>Subcode>Value"`
			Inner []string `xml:"Code>Subcode>Subcode>Value"`
			Text  string   `xml:"Reason>Text"`
		} `xml:"Body>Fault"`
	}
	bad := xml.Unmarshal(data, &env)
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return ErrLogin
	}
	if bad != nil {
		return ErrUnreachable // something else answers there
	}
	if f := env.Fault; f != nil {
		all := strings.Join(append(append(f.Codes, f.Inner...), f.Text), " ")
		if low := strings.ToLower(all); strings.Contains(low, "notauthorized") || strings.Contains(low, "not authorized") || strings.Contains(low, "failedauthentication") {
			return ErrLogin
		}
		return &fault{strings.TrimSpace(all)}
	}
	if res.StatusCode != http.StatusOK {
		return &fault{res.Status}
	}
	if out == nil {
		return nil
	}
	return xml.NewDecoder(bytes.NewReader(data)).Decode(out)
}

// sign builds the header with the password digest, in the time of the camera.
func (d *device) sign(now time.Time) (string, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	created := now.Add(d.skew).UTC().Format("2006-01-02T15:04:05Z")
	sum := sha1.Sum([]byte(string(nonce) + created + d.password)) //nolint:gosec // demanded by ONVIF
	b64 := base64.StdEncoding.EncodeToString
	const wss = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-"
	return `<Security s:mustUnderstand="1" xmlns="` + wss + `wssecurity-secext-1.0.xsd"><UsernameToken><Username>` + escape(d.user) +
		`</Username><Password Type="` + wss + `username-token-profile-1.0#PasswordDigest">` + b64(sum[:]) +
		`</Password><Nonce EncodingType="` + wss + `soap-message-security-1.0#Base64Binary">` + b64(nonce) +
		`</Nonce><Created xmlns="` + wss + `wssecurity-utility-1.0.xsd">` + created + `</Created></UsernameToken></Security>`, nil
}

func hostPort(host, port string) string {
	if port != "" {
		return net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func speed(v float64) float64 { return max(-1, min(v, 1)) }
