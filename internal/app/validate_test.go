package app_test

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/schemasource"
)

const pacs008 = domain.NamespacePrefix + "pacs.008.001.08"

func service(t *testing.T) *app.Service {
	t.Helper()
	catalog := app.NewCatalog()
	if err := schemasource.Bundled(catalog); err != nil {
		t.Fatal(err)
	}
	return app.NewService(catalog)
}

func validate(t *testing.T, doc string) domain.Result {
	t.Helper()
	result, err := service(t).Validate(context.Background(), []byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func size(r domain.Result) int {
	n := len(strings.Join(r.MessageTypes, ""))
	for _, i := range r.Issues {
		n += len(i.Path) + len(i.Message)
	}
	for _, u := range r.SchemasUsed {
		n += len(u.MessageType) + len(u.Source)
	}
	return n
}

// A long wrapper name must not be copied once per element below it.
func TestLongWrapperNameDoesNotMakeDiscoveryQuadratic(t *testing.T) {
	name := strings.Repeat("W", 500_000)
	doc := "<" + name + ">" + strings.Repeat("<a/>", 200_000) + "</" + name + ">"
	s := service(t)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := s.Validate(context.Background(), []byte(doc)); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	// The quadratic walk allocates about 100 GB here. Bytes, unlike seconds, do not
	// depend on how fast the machine is or on the race detector.
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 8<<30 {
		t.Errorf("validation allocated %d MB", allocated>>20)
	}
}

func TestWrapperNamesAreShortenedInPaths(t *testing.T) {
	name := strings.Repeat("W", 100_000)
	result := validate(t, "<"+name+">"+strings.Repeat(`<Document xmlns="`+pacs008+`"/>`, 100)+"</"+name+">")
	if got := size(result); got > 64<<10 {
		t.Errorf("result holds %d bytes of text", got)
	}
}

func TestLongNamesInsideAMessageAreShortened(t *testing.T) {
	name := strings.Repeat("N", 500_000)
	result := validate(t, `<Document xmlns="`+pacs008+`"><`+name+`/></Document>`)
	if got := size(result); got > 4<<10 {
		t.Errorf("result holds %d bytes of text", got)
	}
}

func TestRepeatedMessagesAreListedOnce(t *testing.T) {
	result := validate(t, `<w xmlns:p="`+pacs008+`">`+strings.Repeat("<p:Document/>", 50_000)+"</w>")
	if len(result.MessageTypes) != 1 || len(result.SchemasUsed) != 1 {
		t.Errorf("message_types=%d schemas_used=%d", len(result.MessageTypes), len(result.SchemasUsed))
	}
	if result.ISO20022Valid || !result.Truncated {
		t.Errorf("valid=%v truncated=%v", result.ISO20022Valid, result.Truncated)
	}
}

func TestPathsOfDeepEnvelopesAreBounded(t *testing.T) {
	name := strings.Repeat("W", 1000)
	doc := strings.Repeat("<"+name+">", 60) +
		strings.Repeat(`<Document xmlns="`+pacs008+`"/>`, 100) +
		strings.Repeat("</"+name+">", 60)
	result := validate(t, doc)
	if got := size(result); got > 100<<10 {
		t.Errorf("result holds %d bytes of text", got)
	}
	if path := result.Issues[0].Path; !strings.HasSuffix(path, "/Document") {
		t.Errorf("path lost its end: %q", path)
	}
}

func TestWrappedMessageReportsSkippedEnvelope(t *testing.T) {
	message := `<Document xmlns="` + pacs008 + `"/>`
	if validate(t, message).EnvelopeChecked != true {
		t.Error("a bare Document has no envelope to skip")
	}
	if validate(t, "<w>"+message+"</w>").EnvelopeChecked {
		t.Error("the wrapper was not checked")
	}
}

func TestNamespaceWithSuffixIsNotTheMessage(t *testing.T) {
	result := validate(t, `<Document xmlns="`+pacs008+`x"/>`)
	if result.ISO20022Valid || result.Issues[0].Code != domain.CodeUnknownSchema || len(result.SchemasUsed) != 0 {
		t.Errorf("result = %+v", result)
	}
	if domain.IsMessageNamespace(pacs008 + "x") {
		t.Error("suffix accepted as a message namespace")
	}
}

func TestMoreViolationsThanTheLimitAreMarkedTruncated(t *testing.T) {
	result := validate(t, `<Document xmlns="`+pacs008+`"><FIToFICstmrCdtTrf>`+
		strings.Repeat(`<CdtTrfTxInf/>`, 150)+`</FIToFICstmrCdtTrf></Document>`)
	if len(result.Issues) != domain.MaxIssues || !result.Truncated {
		t.Errorf("issues=%d truncated=%v", len(result.Issues), result.Truncated)
	}
}

func TestListIsOrderedByMessageType(t *testing.T) {
	list := service(t).Schemas()
	if !slices.IsSortedFunc(list, func(a, b domain.SchemaInfo) int { return strings.Compare(a.MessageType, b.MessageType) }) {
		t.Errorf("list is not sorted: %v", list)
	}
}

func TestResultDateIsTheNewestSchemaUsed(t *testing.T) {
	for _, dates := range [][2]string{{"2026-01-01T00:00:00Z", "2025-01-01T00:00:00Z"}, {"2025-01-01T00:00:00Z", "2026-01-01T00:00:00Z"}} {
		result := domain.NewResult()
		result.AddMessage(domain.SchemaInfo{MessageType: "a", UpdatedAt: dates[0]})
		result.AddMessage(domain.SchemaInfo{MessageType: "b", UpdatedAt: dates[1]})
		if result.SchemasUpdatedAt != "2026-01-01T00:00:00Z" {
			t.Errorf("updated at = %s", result.SchemasUpdatedAt)
		}
	}
}

func TestMalformedMessageNamesTheLineOnce(t *testing.T) {
	issue := validate(t, "<a>\n<b></a>").Issues[0]
	if issue.Line != 2 || strings.Contains(issue.Message, "line ") {
		t.Errorf("issue = %+v", issue)
	}
}

// The path of a wrapper must not be built and kept for every message inside it.
func TestManyMessagesInADeepEnvelopeDoNotEachCopyItsPath(t *testing.T) {
	s := service(t)
	allocated := func(depth int) int64 {
		name := strings.Repeat("W", 64)
		doc := []byte(`<w xmlns:p="` + pacs008 + `">` + strings.Repeat("<"+name+">", depth) +
			strings.Repeat("<p:Document/>", 100_000) + strings.Repeat("</"+name+">", depth) + "</w>")
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if _, err := s.Validate(context.Background(), doc); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		return int64(after.TotalAlloc - before.TotalAlloc)
	}
	// One path per message would cost about 400 MB more for the deep document.
	if extra := allocated(59) - allocated(0); extra > 100<<20 {
		t.Errorf("the envelope depth cost %d MB", extra>>20)
	}
}
