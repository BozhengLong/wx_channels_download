package testui

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// TestFileInfo holds metadata for a single test file.
type TestFileInfo struct {
	Path        string     `json:"path"`         // "internal/testui/server_test.go"
	Dir         string     `json:"dir"`          // "internal/testui"
	Name        string     `json:"name"`         // "server_test.go"
	PackagePath string     `json:"package_path"` // "wx_channel/internal/testui"
	Tests       []TestInfo `json:"tests"`
}

// TestInfo holds a single test function's metadata.
type TestInfo struct {
	Name string `json:"name"`
}

type discoverer struct {
	mu     sync.RWMutex
	cached []TestFileInfo
	modDir string
}

func newDiscoverer(modDir string) *discoverer {
	return &discoverer{modDir: modDir}
}

// Discover runs go list -json to find all packages, then parses test files
// with a regex to extract test function names. Results are cached.
func (d *discoverer) Discover() ([]TestFileInfo, error) {
	d.mu.RLock()
	if d.cached != nil {
		d.mu.RUnlock()
		return d.cached, nil
	}
	d.mu.RUnlock()

	cmd := exec.Command("go", "list", "-json", "./...")
	cmd.Dir = d.modDir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}

	var files []TestFileInfo
	decoder := json.NewDecoder(strings.NewReader(string(out)))

	for decoder.More() {
		var pkg struct {
			ImportPath   string
			Dir          string
			TestGoFiles  []string
			XTestGoFiles []string
		}
		if err := decoder.Decode(&pkg); err != nil {
			continue
		}
		allTestFiles := append(pkg.TestGoFiles, pkg.XTestGoFiles...)
		if len(allTestFiles) == 0 {
			continue
		}

		absDir := pkg.Dir
		relDir, err := filepath.Rel(d.modDir, absDir)
		if err != nil {
			relDir = absDir
		}
		// Use forward slashes for consistency
		relDir = filepath.ToSlash(relDir)

		for _, testFile := range allTestFiles {
			absPath := filepath.Join(absDir, testFile)
			tests, err := parseTestFunctions(absPath)
			if err != nil || len(tests) == 0 {
				continue
			}
			relPath := filepath.ToSlash(filepath.Join(relDir, testFile))
			files = append(files, TestFileInfo{
				Path:        relPath,
				Dir:         relDir,
				Name:        testFile,
				PackagePath: pkg.ImportPath,
				Tests:       tests,
			})
		}
	}

	d.mu.Lock()
	d.cached = files
	d.mu.Unlock()

	return files, nil
}

// InvalidateCache clears the cached test list so the next call re-discovers.
func (d *discoverer) InvalidateCache() {
	d.mu.Lock()
	d.cached = nil
	d.mu.Unlock()
}

var testFuncRe = regexp.MustCompile(`func\s+(Test\w+|Benchmark\w+|Fuzz\w+)\s*\(`)

// parseTestFunctions reads a test file and extracts test function names.
func parseTestFunctions(absPath string) ([]TestInfo, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var tests []TestInfo
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		matches := testFuncRe.FindStringSubmatch(scanner.Text())
		if len(matches) >= 2 {
			tests = append(tests, TestInfo{Name: matches[1]})
		}
	}
	return tests, scanner.Err()
}
