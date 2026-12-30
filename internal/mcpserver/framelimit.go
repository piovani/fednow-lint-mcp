package mcpserver

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sync"
)

// MaxFrameBytes is the largest JSON-RPC message that is read, the SDK's own default.
const MaxFrameBytes = 16 << 20

// idWindow is how much of each end of a discarded message is searched for its id.
const idWindow = 4 << 10

var requestID = regexp.MustCompile(`"id"\s*:\s*(-?\d+|"[^"\\]{0,128}")`)

// LimitFrames keeps a message over MaxFrameBytes from ending the session, which is what
// the SDK transport does with one. The message is dropped and answered with an error.
// The server must write its replies to the returned writer, one Write per message.
func LimitFrames(in io.ReadCloser, out io.Writer) (io.ReadCloser, io.Writer) {
	w := &lockedWriter{w: out}
	return &frameReader{in: bufio.NewReader(in), closer: in, out: w}, w
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

type frameReader struct {
	in      *bufio.Reader
	closer  io.Closer
	out     io.Writer
	pending []byte // the rest of the line being handed over
	err     error
}

func (r *frameReader) Close() error { return r.closer.Close() }

func (r *frameReader) Read(p []byte) (int, error) {
	for len(r.pending) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		r.pending, r.err = r.line()
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}

// line returns the next line that is within the limit.
func (r *frameReader) line() ([]byte, error) {
	var line []byte
	for {
		part, err := r.in.ReadSlice('\n')
		line = append(line, part...)
		if len(line) > MaxFrameBytes {
			return nil, r.discard(line, err)
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}

// discard reads an oversized line to its end, keeping only what may hold its id.
func (r *frameReader) discard(line []byte, err error) error {
	head := append([]byte(nil), line[:idWindow]...)
	tail := append([]byte(nil), line[len(line)-idWindow:]...)
	for errors.Is(err, bufio.ErrBufferFull) {
		var part []byte
		part, err = r.in.ReadSlice('\n')
		tail = append(tail, part...)
		tail = tail[len(tail)-idWindow:]
	}
	if writeErr := r.reject(head, tail); writeErr != nil {
		return writeErr
	}
	return err
}

// reject answers a discarded message. Its id is the first one near the start or, when
// the client writes it after the parameters, the last one near the end.
func (r *frameReader) reject(head, tail []byte) error {
	id := "null"
	if m := requestID.FindSubmatch(head); m != nil {
		id = string(m[1])
	} else if all := requestID.FindAllSubmatch(tail, -1); all != nil {
		id = string(all[len(all)-1][1])
	}
	_, err := fmt.Fprintf(r.out,
		`{"jsonrpc":"2.0","id":%s,"error":{"code":-32600,"message":"message is larger than %d bytes and was ignored"}}`+"\n",
		id, MaxFrameBytes)
	return err
}
