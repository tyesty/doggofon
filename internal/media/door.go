package media

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"time"
)

// Door passes TCP connections for the live picture on to go2rtc, which itself would keep any
// number of them and run out of memory. Strangers get no answer from go2rtc and have to go soon.
type Door struct {
	// Port is where go2rtc listens.
	Port int
	// All and Each are how many connections there may be, altogether and from one address.
	All, Each int
	// Patience is how long a connection may last before go2rtc says something.
	Patience time.Duration

	mu    sync.Mutex
	all   int
	from  map[string]int
	wrote time.Time
}

// NewDoor returns a door with limits that a family does not notice.
func NewDoor(port int) *Door {
	return &Door{Port: port, All: 200, Each: 50, Patience: 10 * time.Second}
}

// Serve accepts connections until the context ends.
func (d *Door) Serve(ctx context.Context, l net.Listener) {
	context.AfterFunc(ctx, func() { l.Close() })
	for ctx.Err() == nil {
		c, err := l.Accept()
		if err != nil {
			// For example no more descriptors; that passes.
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		host, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		if !d.enter(host) {
			c.Close()
			continue
		}
		go func() {
			defer d.leave(host)
			d.pass(c)
		}()
	}
}

func (d *Door) enter(host string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.all >= d.All || d.from[host] >= d.Each {
		if time.Since(d.wrote) > sameAgain {
			d.wrote = time.Now()
			slog.Warn("too many connections for the live picture", "from", host, "all", d.all)
		}
		return false
	}
	if d.from == nil {
		d.from = map[string]int{}
	}
	d.all++
	d.from[host]++
	return true
}

func (d *Door) leave(host string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.all--
	if d.from[host]--; d.from[host] == 0 {
		delete(d.from, host)
	}
}

func (d *Door) pass(c net.Conn) {
	defer c.Close()
	// go2rtc only knows its viewers on the address it told them, which is the one they came to.
	host, _, err := net.SplitHostPort(c.LocalAddr().String())
	if err != nil {
		return
	}
	to, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(d.Port)), 5*time.Second)
	if err != nil {
		return
	}
	defer to.Close()
	go func() {
		_, _ = io.Copy(to, c)
		to.Close()
	}()
	first := make([]byte, 2048)
	_ = to.SetReadDeadline(time.Now().Add(d.Patience))
	n, err := to.Read(first)
	if err != nil {
		return
	}
	_ = to.SetReadDeadline(time.Time{})
	if _, err := c.Write(first[:n]); err == nil {
		_, _ = io.Copy(c, to)
	}
}
