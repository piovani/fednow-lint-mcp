package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/piovani/fednow-lint-mcp/internal/validator"
)

// TestStdioEndToEnd builds the real binary and talks to it the way an MCP client does.
func TestStdioEndToEnd(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "fednow-lint-mcp")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.Command(bin, "--schemas", "../../testdata/schemas")
	client := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 3 {
		t.Fatalf("tools = %d, want 3", len(tools.Tools))
	}

	message, err := os.ReadFile("../../testdata/cases/valid/pacs008.xml")
	if err != nil {
		t.Fatal(err)
	}
	path, err := filepath.Abs("../../testdata/cases/invalid/bad_enum.xml")
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range []struct {
		params *mcp.CallToolParams
		valid  bool
	}{
		{&mcp.CallToolParams{Name: "validate_message", Arguments: map[string]any{"xml": string(message)}}, true},
		{&mcp.CallToolParams{Name: "validate_file", Arguments: map[string]any{"path": path}}, false},
	} {
		res, err := session.CallTool(ctx, call.params)
		if err != nil || res.IsError {
			t.Fatalf("%s: err=%v result=%+v", call.params.Name, err, res)
		}
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var result validator.Result
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		if result.ISO20022Valid != call.valid || result.Notice != validator.Notice {
			t.Errorf("%s: %s", call.params.Name, raw)
		}
	}
}
