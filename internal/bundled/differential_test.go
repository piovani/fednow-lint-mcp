package bundled_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/piovani/fednow-lint-mcp/internal/bundled"
	"github.com/piovani/fednow-lint-mcp/internal/validator"
)

const (
	xmllintPath = "/usr/bin/xmllint"
	batchSize   = 500
)

// exemption names one place where libxml2 departs from XSD 1.0 and the engine
// follows the specification. It permits the disagreement, it does not require
// it, because libxml2 versions differ.
type exemption struct {
	reason       string
	engineAccept bool // the engine's verdict in the deviation
	applies      func(doc) bool
}

var exemptions = []exemption{
	{
		// Part 2 section 3.2 fixes whiteSpace="collapse" for date, dateTime,
		// time, gYear and gYearMonth, so XML whitespace around a valid value is
		// removed before checking. libxml2 does not collapse it for these types.
		reason:       "libxml2 does not collapse whitespace around date and time values",
		engineAccept: true,
		applies: func(d doc) bool {
			trimmed := strings.Trim(d.value, " \t\r\n")
			canonical := map[string]string{
				"date": "2000-01-01", "dateTime": "2000-01-01T00:00:00Z", "time": "00:00:00Z",
				"gYear": "2000", "gYearMonth": "2000-01",
			}[d.prim]
			return canonical != "" && trimmed == canonical && d.value != canonical
		},
	},
	{
		// Part 2 sections 4.3.11 and 4.3.12: totalDigits and fractionDigits
		// restrict the value, and trailing zeros of the fraction are not part of
		// it. libxml2 rejects a decimal written with more than 24 digits, leading
		// zeros aside.
		reason:       "libxml2 rejects decimals written with more than 24 digits",
		engineAccept: true,
		applies: func(d doc) bool {
			return d.prim == "decimal" && d.value == "1."+strings.Repeat("0", 27)
		},
	},
	{
		// Part 1 section 3.4.4 (cvc-complex-type 2.3) allows whitespace character
		// children in element-only content, however they are written: CDATA is
		// only syntax. libxml2 treats any CDATA section there as text.
		reason:       "libxml2 rejects a blank CDATA section in element-only content",
		engineAccept: true,
		applies:      func(d doc) bool { return d.kind == "cdata-blank-in-element" },
	},
}

type totals struct {
	sync.Mutex
	schemas, bases, mutations int
	accepted, rejected        map[string]int // by kind, verdicts both sides agree on
	exempted                  map[string]int
}

// TestDifferentialAgainstXmllint checks that the engine and libxml2 give the
// same verdict on valid synthetic instances of every bundled schema and on
// single-defect mutations of them.
func TestDifferentialAgainstXmllint(t *testing.T) {
	if _, err := os.Stat(xmllintPath); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("xmllint is required in CI: %v", err)
		}
		t.Skip("xmllint not installed")
	}
	schemas, err := bundled.Schemas()
	if err != nil {
		t.Fatal(err)
	}
	files, err := fs.Glob(os.DirFS("xsd"), "*.xsd")
	if err != nil || len(files) != len(schemas) {
		t.Fatalf("%d .xsd files but %d schemas in the manifest (%v)", len(files), len(schemas), err)
	}
	engine, err := validator.LoadWithBundled("")
	if err != nil {
		t.Fatal(err)
	}
	sum := &totals{accepted: map[string]int{}, rejected: map[string]int{}, exempted: map[string]int{}}
	t.Run("schemas", func(t *testing.T) {
		for _, s := range schemas {
			t.Run(s.File, func(t *testing.T) {
				t.Parallel()
				compareSchema(t, engine, s, sum)
			})
		}
	})
	t.Logf("compared %d schemas, %d valid instances and %d mutations", sum.schemas, sum.bases, sum.mutations)
	kinds := map[string]bool{}
	for k := range sum.accepted {
		kinds[k] = true
	}
	for k := range sum.rejected {
		kinds[k] = true
	}
	var names []string
	for k := range kinds {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		t.Logf("%-28s accepted by both %6d, rejected by both %6d", k, sum.accepted[k], sum.rejected[k])
	}
	for reason, n := range sum.exempted {
		t.Logf("exempted %d: %s", n, reason)
	}
	if t.Failed() {
		return
	}
	// Guard against a vacuous pass: these mutations must have produced rejections.
	for _, k := range []string{
		"delete", "duplicate", "occurs-over-max", "swap", "wrong-namespace", "no-namespace", "extra-element-end",
		"extra-attribute", "missing-attribute", "attribute-value", "over-long", "bad-enum", "bad-pattern", "bad-decimal",
		"digits", "bad-date", "bad-datetime", "bad-boolean", "base64", "value-whitespace", "text-in-elements",
		"any-twice", "malformed-truncated", "both-choice-branches",
	} {
		if sum.rejected[k] == 0 {
			t.Errorf("no %s mutation was rejected", k)
		}
	}
}

// instances returns the valid documents of a schema and the mutations of them.
func instances(data []byte) (bases, mutations []doc, err error) {
	s, err := readSchema(data)
	if err != nil {
		return nil, nil, err
	}
	g := &generator{s: s, cost: map[string]int{}}
	m := &mutator{g: g, seen: map[string]bool{}}
	seen, covered := map[string]bool{}, map[string]bool{}
	base := func(label string, root *xnode) {
		root.walk(nil, func(n *xnode, _ []int) {
			if n.ct != nil {
				for _, k := range n.kids {
					covered[n.ct.name+"/"+k.name] = true
				}
			}
		})
		x := root.xml()
		if !seen[x] {
			seen[x] = true
			bases = append(bases, doc{label: label, kind: "base", xml: x})
		}
	}

	g.budget = infinite
	minimal := g.instance()
	base("minimal", minimal)
	// Targeted instances are small and reach every type and choice branch, so
	// they are what gets mutated.
	paths, order := g.paths()
	for _, name := range order {
		ct := s.complex[name]
		for v := range choiceWidth(ct.root) {
			root, err := g.targeted(paths[name], name, v)
			if err != nil {
				return nil, nil, err
			}
			base("targeted "+name+" variant "+strconv.Itoa(v), root)
			m.document(root)
		}
	}
	for v := range 6 {
		g.full, g.long, g.variant, g.budget = true, v%2 == 1, v, 1500
		base("full variant "+strconv.Itoa(v), g.instance())
	}
	if missing := uncovered(s, order, covered); len(missing) > 0 {
		return nil, nil, fmt.Errorf("no instance contains %s", strings.Join(missing, ", "))
	}
	return bases, m.docs, g.err
}

// uncovered lists the elements, choice branches included, that the schema allows
// in a reachable type and that no valid instance has there.
func uncovered(s *genSchema, reachable []string, covered map[string]bool) []string {
	var missing []string
	for _, name := range reachable {
		var visit func(*particle)
		visit = func(p *particle) {
			if p == nil {
				return
			}
			if p.kind == "element" && p.max != 0 && !covered[name+"/"+p.name] {
				missing = append(missing, name+"/"+p.name)
			}
			for _, k := range p.kids {
				visit(k)
			}
		}
		visit(s.complex[name].root)
	}
	return missing
}

func compareSchema(t *testing.T, engine *validator.Engine, s bundled.Schema, sum *totals) {
	bases, mutations, err := instances(s.Data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	schemaPath := filepath.Join(dir, "schema.xsd")
	if err := os.WriteFile(schemaPath, s.Data, 0o600); err != nil {
		t.Fatal(err)
	}
	docs := append(slices.Clone(bases), mutations...)
	names := make([]string, len(docs))
	for i, d := range docs {
		names[i] = strconv.Itoa(i) + ".xml"
		if err := os.WriteFile(filepath.Join(dir, names[i]), []byte(d.xml), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oracle := map[string]bool{}
	for chunk := range slices.Chunk(names, batchSize) {
		if err := runXmllint(t.Context(), dir, schemaPath, chunk, oracle); err != nil {
			t.Fatal(err)
		}
	}

	accepted, rejected, exempted := map[string]int{}, map[string]int{}, map[string]int{}
	var disagreements []string
	for i, d := range docs {
		valid, judged := oracle[names[i]]
		if !judged && !d.malformed {
			t.Fatalf("xmllint gave no verdict for %s:\n%.2000s", d.label, d.xml)
		}
		result, err := engine.Validate(t.Context(), []byte(d.xml))
		if err != nil {
			t.Fatalf("%s: %v", d.label, err)
		}
		if d.kind == "base" && !valid {
			t.Fatalf("generator bug: xmllint rejects the %s instance:\n%.3000s", d.label, d.xml)
		}
		switch result.ISO20022Valid {
		case valid:
			if valid {
				accepted[d.kind]++
			} else {
				rejected[d.kind]++
			}
		default:
			if j := slices.IndexFunc(exemptions, func(x exemption) bool {
				return x.engineAccept == result.ISO20022Valid && x.applies(d)
			}); j >= 0 {
				exempted[exemptions[j].reason]++
				continue
			}
			detail := ""
			if len(result.Issues) > 0 {
				detail = ": " + result.Issues[0].Code + " " + result.Issues[0].Message
			}
			disagreements = append(disagreements, fmt.Sprintf("[%s] xmllint valid=%v, engine valid=%v%s",
				d.label, valid, result.ISO20022Valid, detail))
		}
	}
	for _, d := range disagreements {
		t.Errorf("%s: %s", s.File, d)
	}

	sum.Lock()
	defer sum.Unlock()
	sum.schemas++
	sum.bases += len(bases)
	sum.mutations += len(mutations)
	total := 0
	for k, n := range rejected {
		sum.rejected[k] += n
		total += n
	}
	for k, n := range accepted {
		sum.accepted[k] += n
	}
	for k, n := range exempted {
		sum.exempted[k] += n
	}
	if len(bases) == 0 || total == 0 && len(disagreements) == 0 {
		t.Errorf("%d instances and %d rejections: nothing was really compared", len(bases), total)
	}
}

// runXmllint adds the verdict of each named file in dir. A file that is not
// well-formed gets none.
func runXmllint(ctx context.Context, dir, schema string, names []string, verdicts map[string]bool) error {
	args := append([]string{"--noout", "--nonet", "--schema", schema}, names...)
	cmd := exec.CommandContext(ctx, xmllintPath, args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	// The exit status only reflects the worst file; the lines carry the verdicts.
	var exit *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &exit) {
		return err
	}
	wanted := map[string]bool{}
	for _, n := range names {
		wanted[n] = true
	}
	lines := bufio.NewScanner(&stderr)
	lines.Buffer(nil, 64<<20)
	for lines.Scan() {
		if name, ok := strings.CutSuffix(lines.Text(), " validates"); ok && wanted[name] {
			verdicts[name] = true
		} else if name, ok := strings.CutSuffix(lines.Text(), " fails to validate"); ok && wanted[name] {
			verdicts[name] = false
		}
	}
	return lines.Err()
}
