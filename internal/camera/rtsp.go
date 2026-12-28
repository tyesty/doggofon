package camera

import (
	"context"
	"net/url"
	"strings"
)

// RTSP is a network camera of which only the address of the stream is known.
type RTSP struct{}

// ErrBadURL means the address is not a usable camera address.
const ErrBadURL = Invalid("bad_url")

func (RTSP) Info() Info {
	return Info{Kind: "rtsp", Icon: IconCamera, Fields: []Field{{Key: "url", Type: Text, Placeholder: "rtsp://", Help: true}}}
}

func (RTSP) Check(_ context.Context, c Config) (Config, error) {
	raw := strings.TrimSpace(c["url"])
	if err := CheckURL(raw); err != nil {
		return nil, err
	}
	return Config{"url": raw}, nil
}

func (RTSP) Source(c Config) (Source, error) {
	if err := CheckURL(c["url"]); err != nil {
		return Source{}, err
	}
	return Source{RTSP: c["url"]}, nil
}

// CheckURL accepts only plain RTSP addresses. go2rtc understands sources that run programs or
// read files; none of those may come from a form.
func CheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "rtsp" && u.Scheme != "rtsps") || u.Host == "" || u.Fragment != "" ||
		strings.ContainsAny(raw, "\r\n\t #") {
		return ErrBadURL
	}
	return nil
}
