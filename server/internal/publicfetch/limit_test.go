package publicfetch

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"pgregory.net/rapid"
)

// pieces is a body that arrives in pieces of the sizes given, in turn; with eofLast, the last piece
// comes with io.EOF, as some readers do.
type pieces struct {
	data    []byte
	sizes   []int
	next    int
	eofLast bool
}

func (p *pieces) Read(b []byte) (int, error) {
	if len(p.data) == 0 {
		return 0, io.EOF
	}
	n := min(len(b), len(p.data), p.sizes[p.next%len(p.sizes)])
	p.next++
	copy(b, p.data[:n])
	p.data = p.data[n:]
	if p.eofLast && len(p.data) == 0 {
		return n, io.EOF
	}
	return n, nil
}

func (*pieces) Close() error { return nil }

// A body read through the limit, in buffers and pieces of any size, delivers its first min(L, M)
// bytes and then ends: with ErrTooLarge exactly when it is longer than the limit, io.EOF otherwise.
func TestLimitedBodyDeliversThePrefix(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		limit := rapid.IntRange(0, 300).Draw(rt, "limit")
		data := rapid.SliceOfN(rapid.Byte(), 0, 600).Draw(rt, "data")
		src := &pieces{
			data: bytes.Clone(data), sizes: rapid.SliceOfN(rapid.IntRange(1, 2*limit+1), 1, 8).Draw(rt, "pieces"),
			eofLast: rapid.Bool().Draw(rt, "eofLast"),
		}
		body := &limitedBody{body: src, left: int64(limit), max: int64(limit)}
		bufs := rapid.SliceOfN(rapid.IntRange(1, 2*limit+1), 1, 8).Draw(rt, "buffers")
		var got []byte
		var err error
		for i := 0; err == nil; i++ {
			if i > 2*len(data)+10 {
				rt.Fatal("the reads never end")
			}
			buf := make([]byte, bufs[i%len(bufs)])
			var n int
			n, err = body.Read(buf)
			if n < 0 || n > len(buf) {
				rt.Fatalf("read %d bytes into a buffer of %d", n, len(buf))
			}
			got = append(got, buf[:n]...)
		}
		if want := data[:min(len(data), limit)]; !bytes.Equal(got, want) {
			rt.Fatalf("delivered %d bytes, want the first %d", len(got), len(want))
		}
		if tooLarge := errors.Is(err, ErrTooLarge); tooLarge != (len(data) > limit) {
			rt.Fatalf("ended with %v for %d bytes under a limit of %d", err, len(data), limit)
		}
		if len(data) <= limit && !errors.Is(err, io.EOF) {
			rt.Fatalf("ended with %v, want io.EOF", err)
		}
		// A read after the end ends the same way.
		if _, again := body.Read(make([]byte, 1)); again == nil || errors.Is(again, ErrTooLarge) != errors.Is(err, ErrTooLarge) {
			rt.Fatalf("read again after %v: %v", err, again)
		}
	})
}
