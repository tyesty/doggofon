package cameratest

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // demanded by ONVIF
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Onvif is an ONVIF camera that only exists in tests, around a Sim. Like real ones it is wrong
// about its own address and refuses a sign-in with the wrong time.
type Onvif struct {
	*Sim
	User, Password string
	// Clock is how far its clock is off.
	Clock time.Duration
	// Endless ignores the time a movement should take, as some cameras do.
	Endless bool
	// Fixed has no motor.
	Fixed bool
	// Codec is what it films with, H264 when empty.
	Codec string
	// Stream is the address it gives out, a made-up one when empty.
	Stream string

	mu    sync.Mutex
	calls []string
	used  map[string]bool
}

// Calls lists the requests so far.
func (o *Onvif) Calls() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string{}, o.calls...)
}

type onvifRequest struct {
	Token struct {
		Username, Password, Nonce, Created string
	} `xml:"Header>Security>UsernameToken"`
	Body struct {
		Inner []byte `xml:",innerxml"`
	} `xml:"Body"`
}

func (o *Onvif) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var in onvifRequest
	if r.Method != http.MethodPost || xml.Unmarshal(data, &in) != nil {
		http.Error(w, "no", http.StatusBadRequest)
		return
	}
	dec := xml.NewDecoder(bytes.NewReader(in.Body.Inner))
	var call xml.StartElement
	for call.Name.Local == "" {
		t, err := dec.Token()
		if err != nil {
			http.Error(w, "no", http.StatusBadRequest)
			return
		}
		if s, ok := t.(xml.StartElement); ok {
			call = s
		}
	}
	name := call.Name.Local
	o.mu.Lock()
	o.calls = append(o.calls, name)
	o.mu.Unlock()
	if name != "GetSystemDateAndTime" && !o.signed(in) {
		answer(w, http.StatusBadRequest, `<s:Fault><s:Code><s:Value>s:Sender</s:Value><s:Subcode><s:Value>ter:NotAuthorized</s:Value></s:Subcode></s:Code><s:Reason><s:Text>Sender not authorized</s:Text></s:Reason></s:Fault>`)
		return
	}
	var arg struct {
		ProfileToken, PresetToken, PresetName, Timeout string
		Velocity                                       struct {
			PanTilt struct {
				X float64 `xml:"x,attr"`
				Y float64 `xml:"y,attr"`
			}
		}
	}
	if err := dec.DecodeElement(&arg, &call); err != nil {
		http.Error(w, "no", http.StatusBadRequest)
		return
	}
	if strings.Contains(arg.Timeout, ".") {
		// The Tapo C230 trips over fractions of a second and sends back pieces of the request.
		if h, ok := w.(http.Hijacker); ok {
			if conn, _, err := h.Hijack(); err == nil {
				_, _ = io.WriteString(conn, "POST /onvif/service\x00HTTP/1.1\x00\x00Host\x00\r\n\r\n")
				conn.Close()
			}
		}
		return
	}
	if name == "SetPreset" {
		arg.PresetToken = arg.PresetName
	}
	body, err := o.do(r.Context(), name, arg.ProfileToken, arg.PresetToken, arg.Timeout, arg.Velocity.PanTilt.X, arg.Velocity.PanTilt.Y)
	if err != nil {
		answer(w, http.StatusBadRequest, `<s:Fault><s:Code><s:Value>s:Sender</s:Value></s:Code><s:Reason><s:Text>`+err.Error()+`</s:Text></s:Reason></s:Fault>`)
		return
	}
	answer(w, http.StatusOK, `<tds:`+name+`Response>`+body+`</tds:`+name+`Response>`)
}

func (o *Onvif) signed(in onvifRequest) bool {
	if o.User == "" {
		return true
	}
	nonce, _ := base64.StdEncoding.DecodeString(in.Token.Nonce)
	sum := sha1.Sum([]byte(string(nonce) + in.Token.Created + o.Password)) //nolint:gosec // demanded by ONVIF
	at, err := time.Parse(time.RFC3339, in.Token.Created)
	off := time.Since(at) + o.Clock
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.used == nil {
		o.used = map[string]bool{}
	}
	fresh := !o.used[in.Token.Nonce]
	o.used[in.Token.Nonce] = true
	return err == nil && fresh && off.Abs() < 5*time.Second && in.Token.Username == o.User && in.Token.Password == base64.StdEncoding.EncodeToString(sum[:])
}

func (o *Onvif) do(ctx context.Context, name, profile, preset, timeout string, x, y float64) (string, error) {
	const wrong = "http://192.0.2.1" // an address nobody has
	codec := o.Codec
	if codec == "" {
		codec = "H264"
	}
	motor := `<tt:PTZConfiguration token="c"><tt:NodeToken>node</tt:NodeToken></tt:PTZConfiguration>`
	if o.Fixed {
		motor = ""
	}
	switch name {
	case "GetSystemDateAndTime":
		t := time.Now().Add(o.Clock).UTC()
		return fmt.Sprintf(`<tds:SystemDateAndTime><tt:UTCDateTime><tt:Time><tt:Hour>%d</tt:Hour><tt:Minute>%d</tt:Minute><tt:Second>%d</tt:Second></tt:Time><tt:Date><tt:Year>%d</tt:Year><tt:Month>%d</tt:Month><tt:Day>%d</tt:Day></tt:Date></tt:UTCDateTime></tds:SystemDateAndTime>`,
			t.Hour(), t.Minute(), t.Second(), t.Year(), t.Month(), t.Day()), nil
	case "GetCapabilities":
		port, _ := ctx.Value(portKey{}).(string)
		at := wrong + port + "/onvif/service"
		out := `<tds:Capabilities><tt:Media><tt:XAddr>` + at + `</tt:XAddr></tt:Media>`
		if !o.Fixed {
			out += `<tt:PTZ><tt:XAddr>` + at + `</tt:XAddr></tt:PTZ>`
		}
		return out + `</tds:Capabilities>`, nil
	case "GetProfiles":
		one := func(token, codec string, w, h int) string {
			return fmt.Sprintf(`<trt:Profiles token="%s" fixed="true"><tt:Name>%s</tt:Name><tt:VideoEncoderConfiguration token="v"><tt:Encoding>%s</tt:Encoding><tt:Resolution><tt:Width>%d</tt:Width><tt:Height>%d</tt:Height></tt:Resolution></tt:VideoEncoderConfiguration>%s</trt:Profiles>`, token, token, codec, w, h, motor)
		}
		return one("small&amp;1", codec, 640, 360) + one("big", codec, 2880, 1620) + one("photo", "JPEG", 4000, 3000), nil
	case "GetStreamUri":
		if o.Stream != "" {
			return `<trt:MediaUri><tt:Uri>` + html.EscapeString(o.Stream) + `</tt:Uri></trt:MediaUri>`, nil
		}
		return `<trt:MediaUri><tt:Uri>rtsp://192.0.2.1:554/` + strings.ReplaceAll(profile, "&", "-") + `?a=1&amp;b=2</tt:Uri></trt:MediaUri>`, nil
	case "GetNodes":
		return `<tptz:PTZNode token="node"><tt:SupportedPTZSpaces><tt:ContinuousPanTiltVelocitySpace/></tt:SupportedPTZSpaces><tt:MaximumNumberOfPresets>8</tt:MaximumNumberOfPresets></tptz:PTZNode>`, nil
	case "ContinuousMove":
		d, err := time.ParseDuration(strings.ToLower(strings.TrimPrefix(timeout, "PT")))
		if err != nil {
			return "", err
		}
		if o.Endless {
			d = time.Hour
		}
		return "", o.Move(ctx, x, y, d)
	case "Stop":
		return "", o.Stop(ctx)
	case "GetPresets":
		list, err := o.List(ctx)
		out := ""
		for _, p := range list {
			out += `<tptz:Preset token="` + p.ID + `"><tt:Name>` + html.EscapeString(p.Name) + `</tt:Name></tptz:Preset>`
		}
		return out + `<tptz:Preset token="3"/>`, err
	case "SetPreset":
		return `<tptz:PresetToken>9</tptz:PresetToken>`, o.Save(ctx, preset)
	case "RemovePreset":
		return "", o.Remove(ctx, preset)
	case "GotoPreset":
		if preset == "3" {
			return "", nil
		}
		return "", o.GoTo(ctx, preset)
	}
	return "", fmt.Errorf("unknown call %s", name)
}

type portKey struct{}

// WithPort tells the camera the port it listens on, as ":1234".
func (o *Onvif) WithPort(port string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), portKey{}, port)))
	})
}

func answer(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
	w.WriteHeader(code)
	fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tt="http://www.onvif.org/ver10/schema" xmlns:tds="http://www.onvif.org/ver10/device/wsdl" xmlns:trt="http://www.onvif.org/ver10/media/wsdl" xmlns:tptz="http://www.onvif.org/ver20/ptz/wsdl" xmlns:ter="http://www.onvif.org/ver10/error"><s:Body>`+body+`</s:Body></s:Envelope>`)
}
