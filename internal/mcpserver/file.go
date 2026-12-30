package mcpserver

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// MaxFileBytes is the largest message file that is read.
const MaxFileBytes = 2 << 20

// ReadMessageFile reads a regular file of at most MaxFileBytes.
// Its errors never contain file content.
func ReadMessageFile(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("path is required")
	}
	// Stat before opening: opening a FIFO would block.
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	tooLarge := fmt.Errorf("%s: file is larger than %d bytes", path, MaxFileBytes)
	if info.Size() > MaxFileBytes {
		return nil, tooLarge
	}

	f, err := os.Open(path) //nolint:gosec // reading the user-named file is the purpose
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	// One extra byte detects a file that grew after Stat.
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFileBytes {
		return nil, tooLarge
	}
	return data, nil
}
