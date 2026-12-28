package media

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestDoor(t *testing.T) {
	behind, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer behind.Close()
	go func() {
		for {
			c, err := behind.Accept()
			if err != nil {
				return
			}
			go func() { // only answers whom it knows
				defer c.Close()
				b := make([]byte, 5)
				if _, err := io.ReadFull(c, b); err == nil && string(b) == "hello" {
					_, _ = c.Write(b)
					_, _ = io.Copy(c, c)
				}
				_, _ = io.Copy(io.Discard, c)
			}()
		}
	}()
	front, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	d := &Door{Port: behind.Addr().(*net.TCPAddr).Port, All: 10, Each: 3, Patience: 300 * time.Millisecond}
	go d.Serve(ctx, front)
	dial := func(say string) net.Conn {
		t.Helper()
		c, err := net.Dial("tcp", front.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		_, _ = io.WriteString(c, say)
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		return c
	}
	echo := func(c net.Conn, want string) {
		t.Helper()
		b := make([]byte, len(want))
		if _, err := io.ReadFull(c, b); err != nil || string(b) != want {
			t.Fatal(string(b), err)
		}
	}
	gone := func(c net.Conn) {
		t.Helper()
		if n, err := c.Read(make([]byte, 1)); n != 0 || err == nil {
			t.Fatal("still open")
		} else if e, ok := err.(net.Error); ok && e.Timeout() {
			t.Fatal("still open")
		}
	}
	known := dial("hello")
	echo(known, "hello")
	a, b := dial("who?!"), dial("")
	time.Sleep(50 * time.Millisecond)
	gone(dial("hello")) // the fourth from the same address
	gone(a)
	gone(b)
	time.Sleep(50 * time.Millisecond)
	echo(dial("hello"), "hello") // there is room again
	_, _ = io.WriteString(known, "still here")
	echo(known, "still here")
}
