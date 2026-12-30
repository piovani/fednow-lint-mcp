package cli_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/piovani/fednow-lint-mcp/internal/cli"
)

const (
	initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18",` +
		`"capabilities":{},"clientInfo":{"name":"t","version":"1"}}}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"
	ping = `{"jsonrpc":"2.0","id":3,"method":"ping"}` + "\n"
)

// session runs the server over the given input and returns the line replying to each id.
func session(t *testing.T, input string, ids ...string) map[string]string {
	t.Helper()
	in, feed := io.Pipe()
	out, sink := io.Pipe()
	var errs bytes.Buffer
	p := cli.Program{Load: load, Stdin: in, Stdout: sink, Stderr: &errs}
	done := make(chan int, 1)
	go func() {
		done <- p.Run(context.Background(), nil)
		_ = sink.Close()
	}()
	go func() { _, _ = io.WriteString(feed, input) }()

	replies := map[string]string{}
	var pending []byte
	buf := make([]byte, 64<<10)
	for len(replies) < len(ids) {
		n, err := out.Read(buf)
		pending = append(pending, buf[:n]...)
		for {
			line, rest, found := bytes.Cut(pending, []byte("\n"))
			if !found {
				break
			}
			for _, id := range ids {
				if strings.Contains(string(line), `"id":`+id+`,`) {
					replies[id] = string(line)
				}
			}
			pending = rest
		}
		if err != nil {
			t.Fatalf("server stopped after %d of %d replies: %s", len(replies), len(ids), errs.String())
		}
	}
	_ = feed.Close()
	go func() { _, _ = io.Copy(io.Discard, out) }()
	<-done
	return replies
}

func TestOversizedMessageGetsAnErrorAndTheServerGoesOn(t *testing.T) {
	huge := strings.Repeat("a", 17<<20)
	cases := map[string]string{
		"id first": `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"validate_message","arguments":{"xml":"` + huge + `"}}}`,
		"id last":  `{"jsonrpc":"2.0","method":"tools/call","params":{"name":"validate_message","arguments":{"xml":"` + huge + `"}},"id":2}`,
	}
	for name, message := range cases {
		t.Run(name, func(t *testing.T) {
			replies := session(t, initialize+message+"\n"+ping, "2", "3")
			if !strings.Contains(replies["2"], `"code":-32600`) || !strings.Contains(replies["2"], "larger than 16777216 bytes") {
				t.Errorf("reply = %.300s", replies["2"])
			}
			if !strings.Contains(replies["3"], `"result"`) {
				t.Errorf("ping = %.300s", replies["3"])
			}
		})
	}
}

func TestLargeMessageUnderTheLimitIsServed(t *testing.T) {
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"validate_message","arguments":{"xml":"<a/>` +
		strings.Repeat(" ", 15<<20) + `"}}}`
	replies := session(t, initialize+call+"\n", "2")
	if !strings.Contains(replies["2"], `"result"`) {
		t.Errorf("reply = %.300s", replies["2"])
	}
}
