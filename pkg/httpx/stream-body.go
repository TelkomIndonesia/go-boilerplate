package httpx

import (
	"bytes"
	"io"
	"iter"
	"net/http"
)

var _ io.WriterTo = &StreamBody{}
var _ io.Reader = &StreamBody{}

// StreamBody reads from a single-use source iterator. The source must resume
// from its previous position when invoked again after an early stop, and yield
// no further values once exhausted. Read and WriteTo must not run concurrently,
// nor may the source be consumed concurrently elsewhere.
type StreamBody struct {
	source iter.Seq[io.WriterTo]
	buf    bytes.Buffer
}

func NewStreamBody(stream iter.Seq[io.WriterTo]) *StreamBody {
	return &StreamBody{source: stream}
}

func (s *StreamBody) Read(p []byte) (n int, err error) {
	if len(p) == 0 {
		return 0, nil
	}
	if s.buf.Len() == 0 {
		for event := range s.source {
			_, err := event.WriteTo(&s.buf)
			if err != nil {
				return 0, err
			}
			if s.buf.Len() > 0 {
				break
			}
		}
	}
	if s.buf.Len() == 0 {
		return 0, io.EOF
	}
	return s.buf.Read(p)
}

func (s *StreamBody) WriteTo(w io.Writer) (n int64, err error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		flusher = noopFlusher{}
	}
	if s.buf.Len() > 0 {
		wn, err := s.buf.WriteTo(w)
		n += wn
		if err != nil {
			return n, err
		}
		flusher.Flush()
	}
	for e := range s.source {
		wn, err := e.WriteTo(w)
		n += wn
		if err != nil {
			return n, err
		}
		flusher.Flush()
	}
	return n, nil
}

type noopFlusher struct{}

func (noopFlusher) Flush() {}
