package cli

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/messagefile"
	"github.com/piovani/fednow-lint-mcp/internal/report"
)

type fileReport struct {
	File   string         `json:"file"`
	Result *domain.Result `json:"result,omitempty"`
	Error  string         `json:"error,omitempty"`
}

// exitCode says how one file went: the worst code of all files is the program's.
func (r fileReport) exitCode() int {
	switch {
	case r.Result == nil:
		return exitError
	case !r.Result.ISO20022Valid:
		return exitInvalid
	}
	return exitOK
}

func (p Program) validateFiles(ctx context.Context, v app.Validator, paths []string, asJSON bool) int {
	code := exitOK
	reports := make([]fileReport, 0, len(paths))
	for _, path := range paths {
		r := validateFile(ctx, v, path)
		code = max(code, r.exitCode())
		reports = append(reports, r)
	}

	write := p.writeText
	if asJSON {
		write = p.writeJSON
	}
	if err := write(reports); err != nil {
		p.complain(fmt.Sprintf("cannot write results: %v\n", err))
		return exitError
	}
	return code
}

func validateFile(ctx context.Context, v app.Validator, path string) fileReport {
	data, err := messagefile.Read(path)
	if err != nil {
		return fileReport{File: path, Error: err.Error()}
	}
	result, err := v.Validate(ctx, data)
	if err != nil {
		return fileReport{File: path, Error: fmt.Sprintf("%s: %v", path, err)}
	}
	result = result.Normalized()
	return fileReport{File: path, Result: &result}
}

func (p Program) writeJSON(reports []fileReport) error {
	enc := json.NewEncoder(p.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(reports)
}

func (p Program) writeText(reports []fileReport) error {
	for _, r := range reports {
		var err error
		if r.Result == nil {
			_, err = fmt.Fprintf(p.Stderr, "error: %s\n", domain.Printable(r.Error))
		} else {
			_, err = fmt.Fprintf(p.Stdout, "%s\n%s\n\n", domain.Printable(r.File), report.Result(*r.Result))
		}
		if err != nil {
			return err
		}
	}
	return nil
}
