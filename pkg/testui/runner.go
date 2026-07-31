package testui

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// RunStatus represents the current state of a test run.
type RunStatus string

const (
	StatusRunning RunStatus = "running"
	StatusPassed  RunStatus = "passed"
	StatusFailed  RunStatus = "failed"
	StatusError   RunStatus = "error"
)

// DiffKind classifies the type of field-level difference.
type DiffKind string

const (
	DiffChanged DiffKind = "changed" // field exists in both, values differ
	DiffAdded   DiffKind = "added"   // non-zero in actual, zero in expected
	DiffRemoved DiffKind = "removed" // non-zero in expected, zero in actual
)

// FieldDiff describes a single field-level difference.
type FieldDiff struct {
	Field    string      `json:"field"`
	Kind     DiffKind    `json:"kind"`
	Expected interface{} `json:"expected,omitempty"`
	Actual   interface{} `json:"actual,omitempty"`
}

// AssertResult holds the structured result of a single AssertStrictEqual call.
type AssertResult struct {
	Label    string      `json:"label"`
	Passed   bool        `json:"passed"`
	Expected string      `json:"expected,omitempty"`
	Actual   string      `json:"actual,omitempty"`
	Diffs    []FieldDiff `json:"diffs,omitempty"`
}

// RunResult holds the output and metadata for a single test execution.
type RunResult struct {
	RunID      string         `json:"run_id"`
	Pkg        string         `json:"pkg"`
	Test       string         `json:"test"` // empty means all tests in the package
	Status     RunStatus      `json:"status"`
	Output     string         `json:"output"`
	DurationMs int64          `json:"duration_ms"`
	StartedAt  time.Time      `json:"started_at"`
	Assertions []AssertResult `json:"assertions,omitempty"`
}

type runner struct {
	mu      sync.RWMutex
	runs    map[string]*RunResult
	modDir  string
	timeout time.Duration
}

func newRunner(modDir string, timeout time.Duration) *runner {
	r := &runner{
		runs:    make(map[string]*RunResult),
		modDir:  modDir,
		timeout: timeout,
	}
	// periodic cleanup of old runs (every 60 seconds)
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		for range ticker.C {
			r.cleanup()
		}
	}()
	return r
}

// StartRun launches a test execution in a goroutine and returns a run ID.
// If testName is empty, runs all tests in the package.
func (r *runner) StartRun(pkg, testName string) string {
	runID := randID()[:8]

	result := &RunResult{
		RunID:     runID,
		Pkg:       pkg,
		Test:      testName,
		Status:    StatusRunning,
		StartedAt: time.Now(),
	}

	r.mu.Lock()
	r.runs[runID] = result
	r.mu.Unlock()

	go r.execute(runID, pkg, testName)
	return runID
}

// GetResult returns the current result for a run, or nil if not found.
func (r *runner) GetResult(runID string) *RunResult {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.runs[runID]
}

// execute runs the test and populates the result.
func (r *runner) execute(runID, pkg, testName string) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()

	args := []string{"test", "-v", "-count=1"}
	if testName != "" {
		args = append(args, "-run", fmt.Sprintf("^%s$", testName))
	}
	args = append(args, pkg)

	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = r.modDir

	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf

	start := time.Now()
	err := cmd.Run()
	elapsed := time.Since(start).Milliseconds()

	output := outBuf.String()

	r.mu.Lock()
	defer r.mu.Unlock()

	result, ok := r.runs[runID]
	if !ok {
		return
	}

	if ctx.Err() != nil {
		result.Status = StatusError
		output += "\n--- TIMEOUT: test exceeded " + r.timeout.String() + " ---"
	} else if err != nil {
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 0 {
			// shouldn't happen, but be safe
			result.Status = StatusPassed
		} else {
			result.Status = StatusFailed
		}
	} else {
		result.Status = StatusPassed
	}

	result.Output = output
	result.Assertions = parseAssertions(output)
	result.DurationMs = elapsed
}

// parseAssertions extracts <<<ASSERT_START>>> ... <<<ASSERT_END>>> blocks from test output.
func parseAssertions(output string) []AssertResult {
	var results []AssertResult
	scanner := bufio.NewScanner(strings.NewReader(output))
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	inBlock := false
	var buf strings.Builder

	for scanner.Scan() {
		line := scanner.Text()
		if strings.Contains(line, "<<<ASSERT_START>>>") {
			inBlock = true
			buf.Reset()
			continue
		}
		if strings.Contains(line, "<<<ASSERT_END>>>") {
			inBlock = false
			var r AssertResult
			if err := json.Unmarshal([]byte(buf.String()), &r); err == nil {
				results = append(results, r)
			}
			continue
		}
		if inBlock {
			buf.WriteString(line)
		}
	}
	return results
}

// cleanup removes runs older than 5 minutes.
func (r *runner) cleanup() {
	r.mu.Lock()
	defer r.mu.Unlock()

	cutoff := time.Now().Add(-5 * time.Minute)
	for id, run := range r.runs {
		if run.StartedAt.Before(cutoff) {
			delete(r.runs, id)
		}
	}
}

// randID returns a short random hex string suitable for run IDs.
func randID() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		// fallback: timestamp-based
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
