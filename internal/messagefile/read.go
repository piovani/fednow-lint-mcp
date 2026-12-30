// Package messagefile reads the XML message a user points at.
package messagefile

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// MaxBytes is the largest message file that is read.
const MaxBytes = 2 << 20

const maxPathBytes = 4096

// Read reads a regular file of at most MaxBytes.
// Its errors never contain file content.
func Read(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("path is required")
	}
	// Errors quote the path, so an absurd one would fill the reply.
	if len(path) > maxPathBytes {
		return nil, errors.New("path is too long")
	}
	// Stat before opening: opening a FIFO would block.
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	if info.Size() > MaxBytes {
		return nil, tooLarge(path)
	}
	return readLimited(path)
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // reading the user-named file is the purpose
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	// One extra byte detects a file that grew after Stat.
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, tooLarge(path)
	}
	return data, nil
}

func tooLarge(path string) error {
	return fmt.Errorf("%s: file is larger than %d bytes", path, MaxBytes)
}
