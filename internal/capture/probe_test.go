package capture

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestProbe(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	closed := make(chan struct{}, 1)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				line, _ := r.ReadString('\n')
				switch {
				case strings.HasPrefix(line, "DESCRIBE") && strings.Contains(line, "/on "):
					io.WriteString(c, "RTSP/1.0 200 OK\r\nCSeq: 1\r\n\r\n")
					io.Copy(io.Discard, r)
					closed <- struct{}{}
				case strings.Contains(line, "/off "):
					io.WriteString(c, "RTSP/1.0 404 Not Found\r\nCSeq: 1\r\n\r\n")
				default: // never answers
					io.Copy(io.Discard, r)
				}
			}()
		}
	}()
	at := "rtsp://" + l.Addr().String()
	end, there := probe(t.Context(), at+"/on")
	if !there {
		t.Fatal("a stream that runs is not there")
	}
	select {
	case <-closed:
		t.Error("let go before ffmpeg came")
	case <-time.After(50 * time.Millisecond):
	}
	end()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("the question stays open")
	}
	if _, there := probe(t.Context(), at+"/off"); there {
		t.Error("a stream without a camera is there")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, there := probe(ctx, at+"/silent"); there {
		t.Error("a stream that never answers is there")
	}
	if _, there := probe(t.Context(), "/tmp/film.mp4"); !there {
		t.Error("a file has to be left to ffmpeg")
	}
}
