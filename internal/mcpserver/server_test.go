package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/piovani/fednow-lint-mcp/internal/validator"
)

type fake struct {
	res     validator.Result
	err     error
	schemas []validator.SchemaInfo
	got     []byte
}

func (f *fake) Validate(_ context.Context, xml []byte) (validator.Result, error) {
	f.got = xml
	return f.res, f.err
}

func (f *fake) Schemas() []validator.SchemaInfo { return f.schemas }

func connect(t *testing.T, v validator.Validator) *mcp.ClientSession {
	t.Helper()
	ctx := t.Context()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := New(v, "1.2.3").Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Wait()
	})
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (res *mcp.CallToolResult, text, structured string) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("protocol error: %v", err)
	}
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	if res.StructuredContent != nil {
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		structured = string(b)
	}
	return res, sb.String(), structured
}

func TestToolList(t *testing.T) {
	cs := connect(t, &fake{})
	if got := cs.InitializeResult().ServerInfo.Version; got != "1.2.3" {
		t.Errorf("version = %q", got)
	}
	list, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"validate_message": {"xml"}, "validate_file": {"path"}, "list_schemas": {}}
	if len(list.Tools) != len(want) {
		t.Fatalf("got %d tools", len(list.Tools))
	}
	for _, tool := range list.Tools {
		params, ok := want[tool.Name]
		if !ok {
			t.Fatalf("unexpected tool %q", tool.Name)
		}
		a := tool.Annotations
		if a == nil || !a.ReadOnlyHint || !a.IdempotentHint ||
			a.DestructiveHint == nil || *a.DestructiveHint || a.OpenWorldHint == nil || *a.OpenWorldHint {
			t.Errorf("%s: annotations %+v", tool.Name, a)
		}
		for _, s := range []string{"ISO 20022 XSD", "FedNow rules are NOT checked"} {
			if !strings.Contains(tool.Description, s) {
				t.Errorf("%s: description lacks %q", tool.Name, s)
			}
		}
		var in struct {
			Type       string `json:"type"`
			Properties map[string]struct {
				Type        string `json:"type"`
				Description string `json:"description"`
			} `json:"properties"`
			Required []string `json:"required"`
		}
		b, _ := json.Marshal(tool.InputSchema)
		if err := json.Unmarshal(b, &in); err != nil {
			t.Fatalf("%s: %v in %s", tool.Name, err, b)
		}
		if in.Type != "object" || len(in.Properties) != len(params) || len(in.Required) != len(params) {
			t.Errorf("%s: input schema %s", tool.Name, b)
		}
		for _, p := range params {
			if in.Properties[p].Type != "string" || in.Properties[p].Description == "" {
				t.Errorf("%s: property %s in %s", tool.Name, p, b)
			}
		}
		out, _ := json.Marshal(tool.OutputSchema)
		if tool.OutputSchema == nil || strings.Contains(string(out), `"null"`) {
			t.Errorf("%s: output schema %s", tool.Name, out)
		}
	}
}

func TestValidateMessage(t *testing.T) {
	f := &fake{res: validator.Result{
		Issues:    []validator.Issue{{Code: "MISSING_ELEMENT", Path: "/Document/X", Line: 7, Message: "X is required"}},
		Truncated: true,
	}}
	res, text, structured := call(t, connect(t, f), "validate_message", map[string]any{"xml": "<a/>"})
	if res.IsError {
		t.Fatal(text)
	}
	if string(f.got) != "<a/>" {
		t.Errorf("validator got %q", f.got)
	}
	for _, s := range []string{"INVALID", "MISSING_ELEMENT", "/Document/X", "line 7", "X is required", "More issues", validator.Notice} {
		if !strings.Contains(text, s) {
			t.Errorf("text lacks %q:\n%s", s, text)
		}
	}
	for _, s := range []string{`"message_types":[]`, `"iso20022_valid":false`, `"fednow_rules_checked":false`, "NOT checked"} {
		if !strings.Contains(structured, s) {
			t.Errorf("structured lacks %q: %s", s, structured)
		}
	}
}

func TestValidateMessageValid(t *testing.T) {
	f := &fake{res: validator.Result{ISO20022Valid: true, MessageTypes: []string{"pacs.008.001.08"}}}
	_, text, structured := call(t, connect(t, f), "validate_message", map[string]any{"xml": "<a/>"})
	for _, s := range []string{"VALID", "pacs.008.001.08", "Envelope was NOT checked", validator.Notice} {
		if !strings.Contains(text, s) {
			t.Errorf("text lacks %q:\n%s", s, text)
		}
	}
	if strings.Contains(text, "INVALID") || !strings.Contains(structured, `"issues":[]`) {
		t.Errorf("text %s\nstructured %s", text, structured)
	}
}

func TestValidateErrorIsToolError(t *testing.T) {
	cs := connect(t, &fake{err: errors.New("boom")})
	res, text, _ := call(t, cs, "validate_message", map[string]any{"xml": "<a/>"})
	if !res.IsError || !strings.Contains(text, "boom") {
		t.Errorf("IsError=%v text=%q", res.IsError, text)
	}
}

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "m.xml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestValidateFile(t *testing.T) {
	f := &fake{res: validator.Result{ISO20022Valid: true}}
	res, text, _ := call(t, connect(t, f), "validate_file", map[string]any{"path": write(t, "<secret/>")})
	if res.IsError || string(f.got) != "<secret/>" || strings.Contains(text, "secret") {
		t.Errorf("IsError=%v got=%q text=%q", res.IsError, f.got, text)
	}
}

func TestValidateFileAtLimit(t *testing.T) {
	f := &fake{}
	res, text, _ := call(t, connect(t, f), "validate_file", map[string]any{"path": write(t, strings.Repeat("a", MaxFileBytes))})
	if res.IsError || len(f.got) != MaxFileBytes {
		t.Errorf("IsError=%v len=%d text=%.200q", res.IsError, len(f.got), text)
	}
}

func TestValidateFileRejects(t *testing.T) {
	for name, tc := range map[string]struct{ path, want string }{
		"too large": {write(t, strings.Repeat("a", MaxFileBytes+1)), "larger than"},
		"missing":   {filepath.Join(t.TempDir(), "nope.xml"), "no such file"},
		"directory": {t.TempDir(), "not a regular file"},
		"device":    {os.DevNull, "not a regular file"},
		"empty":     {"", "path is required"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fake{}
			res, text, _ := call(t, connect(t, f), "validate_file", map[string]any{"path": tc.path})
			if !res.IsError || f.got != nil || !strings.Contains(text, tc.want) || strings.Contains(text, "aaaa") {
				t.Errorf("IsError=%v text=%.200q", res.IsError, text)
			}
		})
	}
}

func TestValidateFileErrorHidesContent(t *testing.T) {
	f := &fake{err: errors.New("cannot parse SECRET")}
	res, text, _ := call(t, connect(t, f), "validate_file", map[string]any{"path": write(t, "SECRET")})
	if !res.IsError || strings.Contains(text, "SECRET") || !strings.Contains(text, "--schemas") {
		t.Errorf("IsError=%v text=%q", res.IsError, text)
	}
}

func TestListSchemas(t *testing.T) {
	res, text, structured := call(t, connect(t, &fake{}), "list_schemas", nil)
	if res.IsError || !strings.Contains(structured, `"schemas":[]`) {
		t.Errorf("structured %s", structured)
	}
	for _, s := range []string{"No schemas loaded", "--schemas", "FEDNOW_LINT_SCHEMAS", validator.Notice} {
		if !strings.Contains(text, s) {
			t.Errorf("text lacks %q: %s", s, text)
		}
	}

	f := &fake{schemas: []validator.SchemaInfo{{MessageType: "pacs.008.001.08", Namespace: "urn:x", File: "p.xsd"}}}
	_, text, structured = call(t, connect(t, f), "list_schemas", nil)
	if !strings.Contains(text, "pacs.008.001.08") || !strings.Contains(text, validator.Notice) ||
		!strings.Contains(structured, `"message_type":"pacs.008.001.08"`) {
		t.Errorf("text %s\nstructured %s", text, structured)
	}
}
