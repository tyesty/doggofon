package media

import (
	"io"
	"strings"
	"testing"
	"time"
)

func TestTheSameLineIsWrittenOnce(t *testing.T) {
	var out strings.Builder
	q := &quiet{out: &out}
	for _, s := range []string{"22:46:14.842 ERR EOF source=a\n22:46:1", "6.923 ERR EOF source=a\n", "22:46:17.000 ERR EOF source=b\n", "22:46:18.000 ERR rtsp://me:pw@10.0.0.1/x\n"} {
		if n, err := io.WriteString(q, s); n != len(s) || err != nil {
			t.Fatal(n, err)
		}
	}
	if got := out.String(); got != "22:46:14.842 ERR EOF source=a\n22:46:17.000 ERR EOF source=b\n22:46:18.000 ERR rtsp://***@10.0.0.1/x\n" {
		t.Error(got)
	}
	out.Reset()
	q.line("22:57:00.000 ERR EOF source=a", time.Now().Add(sameAgain))
	if !strings.Contains(out.String(), "(1 more since ") {
		t.Error(out.String())
	}
}
