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
	transport := &mcp.IOTransport{Reader: p.Stdin, Writer: nopWriteCloser{p.Stdout}}
	if err := mcpserver.New(v, p.Version).Run(ctx, transport); err != nil {
		// The error is not printed: protocol errors can quote message content.
		p.complain("server stopped: connection error\n")
		return exitError
	}
	return exitOK
}
