package capture

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

const (
	// probeTimeout is how long the way to a camera may take until it gives something.
	probeTimeout = 20 * time.Second
	// probeHold is how long the question stays open, so that the camera is not let go before
	// ffmpeg has connected as well.
	probeHold = 10 * time.Second
)

// probe asks whether a stream gives anything, without starting a program: most cameras are phones
// that are not filming, and they are asked every few seconds. The returned function ends the question.
func probe(ctx context.Context, address string) (end func(), there bool) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "rtsp" {
		return func() {}, true // only ffmpeg can tell
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return nil, false
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	_, err = fmt.Fprintf(c, "DESCRIBE %s RTSP/1.0\r\nCSeq: 1\r\nAccept: application/sdp\r\n\r\n", address)
	status := ""
	if err == nil {
		status, err = bufio.NewReader(c).ReadString('\n')
	}
	if !stop() || err != nil || !strings.HasPrefix(status, "RTSP/1.0 200 ") {
		c.Close()
		return nil, false
	}
	hold := time.AfterFunc(probeHold, func() { c.Close() })
	return func() { hold.Stop(); c.Close() }, true
}
