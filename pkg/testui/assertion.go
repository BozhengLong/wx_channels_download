package testui

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

// TestingT is the subset of testing.TB used by structured assertions.
type TestingT interface {
	Helper()
	Errorf(format string, args ...any)
}

var assertionOutputMu sync.Mutex

// AssertStrictEqual recursively compares structs, maps, slices, arrays,
// pointers, interfaces, and scalar values. It emits a structured result that
// the TestUI runner can display as a field-level diff.
func AssertStrictEqual(t TestingT, label string, expected, actual any) bool {
	t.Helper()

	result := AssertResult{
		Label:  label,
		Passed: true,
	}
	result.Diffs = Compare(expected, actual)
	if len(result.Diffs) > 0 {
		result.Passed = false
		result.Expected = formatJSON(expected)
		result.Actual = formatJSON(actual)
	}
	EmitAssertion(result)

	if !result.Passed {
		lines := make([]string, 0, len(result.Diffs))
		for _, diff := range result.Diffs {
			switch diff.Kind {
			case DiffAdded:
				lines = append(lines, fmt.Sprintf("  %s: unexpected %v", diff.Field, diff.Actual))
			case DiffRemoved:
				lines = append(lines, fmt.Sprintf("  %s: expected %v, missing", diff.Field, diff.Expected))
			default:
				lines = append(lines, fmt.Sprintf("  %s: expected %v, got %v", diff.Field, diff.Expected, diff.Actual))
			}
		}
		t.Errorf("%s:\n%s\n<<<EXPECTED_JSON>>>\n%s\n<<<ACTUAL_JSON>>>\n%s\n<<<END_DIFF>>>",
			label, strings.Join(lines, "\n"), result.Expected, result.Actual)
	}
	return result.Passed
}

// Compare returns stable, recursive differences between expected and actual.
func Compare(expected, actual any) []FieldDiff {
	var diffs []FieldDiff
	visited := make(map[visit]bool)
	compareValues(reflect.ValueOf(expected), reflect.ValueOf(actual), "", &diffs, visited)
	return diffs
}

// EmitAssertion writes one machine-readable assertion block for the runner.
func EmitAssertion(result AssertResult) {
	data, err := json.Marshal(result)
	if err != nil {
		return
	}
	assertionOutputMu.Lock()
	defer assertionOutputMu.Unlock()
	fmt.Fprintf(os.Stderr, "<<<ASSERT_START>>>\n%s\n<<<ASSERT_END>>>\n", data)
}

type visit struct {
	expected uintptr
	actual   uintptr
	typ      reflect.Type
}

func compareValues(expected, actual reflect.Value, path string, diffs *[]FieldDiff, visited map[visit]bool) {
	expected = unwrapInterface(expected)
	actual = unwrapInterface(actual)

	if !expected.IsValid() || !actual.IsValid() {
		if expected.IsValid() == actual.IsValid() {
			return
		}
		appendMissingDiff(expected, actual, displayPath(path), diffs)
		return
	}
	if expected.Kind() == reflect.Pointer && actual.Kind() != reflect.Pointer {
		if expected.IsNil() {
			appendMissingDiff(expected, actual, displayPath(path), diffs)
			return
		}
		compareValues(expected.Elem(), actual, path, diffs, visited)
		return
	}
	if actual.Kind() == reflect.Pointer && expected.Kind() != reflect.Pointer {
		if actual.IsNil() {
			appendMissingDiff(expected, actual, displayPath(path), diffs)
			return
		}
		compareValues(expected, actual.Elem(), path, diffs, visited)
		return
	}
	if expected.Type() != actual.Type() {
		*diffs = append(*diffs, FieldDiff{
			Field:    displayPath(path),
			Kind:     DiffChanged,
			Expected: snapshotValue(expected),
			Actual:   snapshotValue(actual),
		})
		return
	}

	if expected.Kind() == reflect.Pointer {
		if expected.IsNil() || actual.IsNil() {
			if expected.IsNil() != actual.IsNil() {
				appendMissingDiff(expected, actual, displayPath(path), diffs)
			}
			return
		}
		key := visit{expected: expected.Pointer(), actual: actual.Pointer(), typ: expected.Type()}
		if visited[key] {
			return
		}
		visited[key] = true
		compareValues(expected.Elem(), actual.Elem(), path, diffs, visited)
		return
	}

	if isAtomicStruct(expected.Type()) {
		appendValueDiff(expected, actual, displayPath(path), diffs)
		return
	}

	switch expected.Kind() {
	case reflect.Struct:
		exported := 0
		for i := 0; i < expected.NumField(); i++ {
			field := expected.Type().Field(i)
			if field.PkgPath != "" {
				continue
			}
			exported++
			compareValues(expected.Field(i), actual.Field(i), joinField(path, field.Name), diffs, visited)
		}
		if exported == 0 {
			appendValueDiff(expected, actual, displayPath(path), diffs)
		}
	case reflect.Slice:
		if expected.IsNil() != actual.IsNil() {
			appendMissingDiff(expected, actual, displayPath(path), diffs)
			return
		}
		compareSequences(expected, actual, path, diffs, visited)
	case reflect.Array:
		compareSequences(expected, actual, path, diffs, visited)
	case reflect.Map:
		compareMaps(expected, actual, path, diffs, visited)
	default:
		appendValueDiff(expected, actual, displayPath(path), diffs)
	}
}

func compareSequences(expected, actual reflect.Value, path string, diffs *[]FieldDiff, visited map[visit]bool) {
	common := expected.Len()
	if actual.Len() < common {
		common = actual.Len()
	}
	for i := 0; i < common; i++ {
		compareValues(expected.Index(i), actual.Index(i), fmt.Sprintf("%s[%d]", path, i), diffs, visited)
	}
	for i := common; i < expected.Len(); i++ {
		*diffs = append(*diffs, FieldDiff{
			Field:    displayPath(fmt.Sprintf("%s[%d]", path, i)),
			Kind:     DiffRemoved,
			Expected: snapshotValue(expected.Index(i)),
		})
	}
	for i := common; i < actual.Len(); i++ {
		*diffs = append(*diffs, FieldDiff{
			Field:  displayPath(fmt.Sprintf("%s[%d]", path, i)),
			Kind:   DiffAdded,
			Actual: snapshotValue(actual.Index(i)),
		})
	}
}

func compareMaps(expected, actual reflect.Value, path string, diffs *[]FieldDiff, visited map[visit]bool) {
	if expected.IsNil() != actual.IsNil() {
		appendMissingDiff(expected, actual, displayPath(path), diffs)
		return
	}

	keys := make(map[string]reflect.Value, expected.Len()+actual.Len())
	for _, key := range expected.MapKeys() {
		keys[fmt.Sprint(snapshotValue(key))] = key
	}
	for _, key := range actual.MapKeys() {
		keys[fmt.Sprint(snapshotValue(key))] = key
	}
	names := make([]string, 0, len(keys))
	for name := range keys {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		key := keys[name]
		expectedValue := expected.MapIndex(key)
		actualValue := actual.MapIndex(key)
		keyPath := fmt.Sprintf("%s[%q]", path, name)
		if !expectedValue.IsValid() || !actualValue.IsValid() {
			appendMissingDiff(expectedValue, actualValue, displayPath(keyPath), diffs)
			continue
		}
		compareValues(expectedValue, actualValue, keyPath, diffs, visited)
	}
}

func appendValueDiff(expected, actual reflect.Value, path string, diffs *[]FieldDiff) {
	if valuesEqual(expected, actual) {
		return
	}
	kind := DiffChanged
	if isZero(expected) && !isZero(actual) {
		kind = DiffAdded
	} else if !isZero(expected) && isZero(actual) {
		kind = DiffRemoved
	}
	*diffs = append(*diffs, FieldDiff{
		Field:    path,
		Kind:     kind,
		Expected: snapshotValue(expected),
		Actual:   snapshotValue(actual),
	})
}

func appendMissingDiff(expected, actual reflect.Value, path string, diffs *[]FieldDiff) {
	diff := FieldDiff{Field: path}
	if !expected.IsValid() || isNil(expected) {
		diff.Kind = DiffAdded
		diff.Actual = snapshotValue(actual)
	} else {
		diff.Kind = DiffRemoved
		diff.Expected = snapshotValue(expected)
	}
	*diffs = append(*diffs, diff)
}

func valuesEqual(expected, actual reflect.Value) bool {
	if expected.CanInterface() && actual.CanInterface() {
		return reflect.DeepEqual(expected.Interface(), actual.Interface())
	}
	return fmt.Sprint(snapshotValue(expected)) == fmt.Sprint(snapshotValue(actual))
}

func snapshotValue(value reflect.Value) any {
	value = unwrapInterface(value)
	if !value.IsValid() || isNil(value) {
		return nil
	}
	if value.CanInterface() {
		candidate := value.Interface()
		if _, err := json.Marshal(candidate); err == nil {
			return candidate
		}
		return fmt.Sprintf("%#v", candidate)
	}
	return fmt.Sprint(value)
}

func unwrapInterface(value reflect.Value) reflect.Value {
	for value.IsValid() && value.Kind() == reflect.Interface {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}
	return value
}

func isNil(value reflect.Value) bool {
	if !value.IsValid() {
		return true
	}
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func isZero(value reflect.Value) bool {
	return !value.IsValid() || value.IsZero()
}

func isAtomicStruct(typ reflect.Type) bool {
	return typ == reflect.TypeOf(time.Time{})
}

func joinField(path, field string) string {
	if path == "" {
		return field
	}
	return path + "." + field
}

func displayPath(path string) string {
	if path == "" {
		return "$"
	}
	return path
}

func formatJSON(value any) string {
	data, err := json.MarshalIndent(value, "", "  ")
	if err == nil {
		return string(data)
	}
	return fmt.Sprintf("%#v", value)
}
