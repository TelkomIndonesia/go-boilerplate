package httpx

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestStreamBodyReadThenWriteTo(t *testing.T) {
	events := make(chan io.WriterTo, 2)
	events <- strings.NewReader("first")
	events <- strings.NewReader("second")
	close(events)
	body := NewStreamBody(func(yield func(io.WriterTo) bool) {
		for event := range events {
			if !yield(event) {
				return
			}
		}
	})
	prefix := make([]byte, 2)
	if n, err := body.Read(prefix); n != 2 || err != nil || string(prefix) != "fi" {
		t.Fatalf("Read = %d, %v, %q", n, err, prefix)
	}
	var out bytes.Buffer
	n, err := body.WriteTo(&out)
	if err != nil || n != 9 || out.String() != "rstsecond" {
		t.Fatalf("WriteTo = %d, %v, %q", n, err, out.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestStreamBodyBufferedWriteError(t *testing.T) {
	events := make(chan io.WriterTo, 1)
	events <- strings.NewReader("abc")
	close(events)
	body := NewStreamBody(func(yield func(io.WriterTo) bool) {
		for event := range events {
			if !yield(event) {
				return
			}
		}
	})
	if _, err := body.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := body.WriteTo(failingWriter{}); err == nil {
		t.Fatal("expected write error")
	}
	var out bytes.Buffer
	if _, err := body.WriteTo(&out); err != nil || out.String() != "bc" {
		t.Fatalf("retry = %q, %v", out.String(), err)
	}
}
