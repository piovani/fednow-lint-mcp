package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The binaries redistribute these modules, so their license texts must ship with them.
func TestThirdPartyLicensesCoverEveryLinkedModule(t *testing.T) {
	file, err := os.ReadFile("../../THIRD_PARTY_LICENSES")
	if err != nil {
		t.Fatal(err)
	}
	all := string(file)
	seen := map[string]bool{}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Dir}}{{end}}{{end}}", ".")
		cmd.Env = append(os.Environ(), "GOOS="+goos)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			path, dir, _ := strings.Cut(line, "\t")
			if path == "" || seen[path] {
				continue
			}
			seen[path] = true
			license, err := os.ReadFile(filepath.Join(dir, "LICENSE"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(all, "\n"+path+"\n") || !strings.Contains(all, string(license)) {
				t.Errorf("%s is linked but its license is missing: run scripts/third-party-licenses.sh", path)
			}
		}
	}
	if !strings.Contains(all, "\nGo standard library and runtime\n") {
		t.Error("the Go license is missing")
	}
}
