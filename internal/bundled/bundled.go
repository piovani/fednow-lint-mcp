// Package bundled embeds the ISO 20022 schemas shipped with the binary. See NOTICE.
package bundled

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

//go:embed manifest.json xsd/*.xsd
var files embed.FS

// Schema is one embedded file and when it was downloaded from iso20022.org.
type Schema struct {
	File         string `json:"file"`
	SHA256       string `json:"sha256"`
	DownloadedAt string `json:"downloaded_at"`
	Data         []byte `json:"-"`
}

// Schemas returns the embedded schemas, verified against the manifest.
func Schemas() ([]Schema, error) {
	raw, err := files.ReadFile("manifest.json")
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Files []Schema `json:"files"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("bundled manifest: %w", err)
	}
	for i, s := range manifest.Files {
		data, err := files.ReadFile("xsd/" + s.File)
		if err != nil {
			return nil, err
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != s.SHA256 {
			return nil, fmt.Errorf("bundled schema %s does not match the manifest", s.File)
		}
		manifest.Files[i].Data = data
	}
	return manifest.Files, nil
}
