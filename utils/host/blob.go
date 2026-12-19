package host

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// saveBlob writes data to a new, uniquely named file under user's blob
// directory, returning the path to record as an index entry's
// BlobRef.
func saveBlob(dataDir, user string, data io.Reader) (string, error) {
	dir := filepath.Join(dataDir, user, "blobs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("server: %w", err)
	}

	f, err := os.CreateTemp(dir, "blob-*")
	if err != nil {
		return "", fmt.Errorf("server: creating blob: %w", err)
	}
	defer f.Close()

	if _, err := io.Copy(f, data); err != nil {
		return "", fmt.Errorf("server: writing blob: %w", err)
	}
	return f.Name(), nil
}

// readBlob returns the raw bytes stored at ref.
func readBlob(ref string) ([]byte, error) {
	data, err := os.ReadFile(ref)
	if err != nil {
		return nil, fmt.Errorf("server: reading blob: %w", err)
	}
	return data, nil
}
