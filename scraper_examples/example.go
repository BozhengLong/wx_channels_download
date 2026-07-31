// Package example provides stable access to scraper fixtures.
package example

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// Load reads a fixture using a slash-separated path relative to scraper_examples.
func Load(path string) ([]byte, error) {
	if !fs.ValidPath(path) {
		return nil, fmt.Errorf("invalid scraper example path %q", path)
	}

	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		return nil, fmt.Errorf("resolve scraper_examples directory")
	}
	fullPath := filepath.Join(filepath.Dir(filename), filepath.FromSlash(path))
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, fmt.Errorf("load scraper example %q: %w", path, err)
	}
	return data, nil
}
