package cli

import (
	"context"
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/mcpserver"
)

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func (p Program) serve(ctx context.Context, v app.Validator) int {
	in, out := mcpserver.LimitFrames(p.Stdin, p.Stdout)
	// The limit is enforced by LimitFrames, so the SDK's own never triggers.
	transport := &mcp.IOTransport{Reader: in, Writer: nopWriteCloser{out}, MaxLineLength: 2 * mcpserver.MaxFrameBytes}
	if err := mcpserver.New(v, p.Version).Run(ctx, transport); err != nil {
		// The error is not printed: protocol errors can quote message content.
		p.complain("server stopped: connection error\n")
		return exitError
	}
	return exitOK
}
