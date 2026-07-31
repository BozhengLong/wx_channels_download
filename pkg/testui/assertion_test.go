package testui

import (
	"encoding/json"
	"strings"
	"testing"
)

type strictDiffFixture struct {
	Name     string
	Metadata map[string][]strictDiffChild
	Optional *strictDiffChild
}

type strictDiffChild struct {
	ID    int
	Label string
}

func TestCompareRecursesThroughComplexValues(t *testing.T) {
	expected := strictDiffFixture{
		Name: "video",
		Metadata: map[string][]strictDiffChild{
			"items": {{ID: 1, Label: "first"}},
		},
		Optional: &strictDiffChild{ID: 2, Label: "expected"},
	}
	actual := strictDiffFixture{
		Name: "video",
		Metadata: map[string][]strictDiffChild{
			"items": {{ID: 1, Label: "changed"}, {ID: 3, Label: "added"}},
		},
		Optional: &strictDiffChild{ID: 2},
	}

	diffs := Compare(expected, actual)
	if len(diffs) != 3 {
		t.Fatalf("diff count = %d, want 3: %+v", len(diffs), diffs)
	}

	assertFieldDiff(t, diffs[0], `Metadata["items"][0].Label`, DiffChanged)
	assertFieldDiff(t, diffs[1], `Metadata["items"][1]`, DiffAdded)
	assertFieldDiff(t, diffs[2], "Optional.Label", DiffRemoved)
}

func TestCompareEqualPointersAndValues(t *testing.T) {
	value := strictDiffChild{ID: 1, Label: "same"}
	if diffs := Compare(&value, &strictDiffChild{ID: 1, Label: "same"}); len(diffs) != 0 {
		t.Fatalf("unexpected diffs: %+v", diffs)
	}
	if diffs := Compare(value, &strictDiffChild{ID: 1, Label: "same"}); len(diffs) != 0 {
		t.Fatalf("value/pointer produced unexpected diffs: %+v", diffs)
	}
}

func TestParseAssertionsReadsStructuredStrictDiff(t *testing.T) {
	output := "before\n<<<ASSERT_START>>>\n" +
		`{"label":"nested","passed":false,"diffs":[{"field":"Child.Name","kind":"changed","expected":"a","actual":"b"}]}` +
		"\n<<<ASSERT_END>>>\nafter"

	results := parseAssertions(output)
	if len(results) != 1 {
		t.Fatalf("assertion count = %d, want 1", len(results))
	}
	if results[0].Label != "nested" || results[0].Passed {
		t.Fatalf("unexpected assertion: %+v", results[0])
	}
	if len(results[0].Diffs) != 1 || results[0].Diffs[0].Field != "Child.Name" {
		t.Fatalf("unexpected diffs: %+v", results[0].Diffs)
	}
}

func TestParseAssertionsSupportsLargeComplexValues(t *testing.T) {
	data, err := json.Marshal(AssertResult{
		Label:    "large",
		Passed:   false,
		Expected: strings.Repeat("x", 70*1024),
		Actual:   strings.Repeat("y", 70*1024),
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	output := "<<<ASSERT_START>>>\n" + string(data) + "\n<<<ASSERT_END>>>"
	results := parseAssertions(output)
	if len(results) != 1 || results[0].Label != "large" {
		t.Fatalf("large assertion was not parsed: %+v", results)
	}
}

func assertFieldDiff(t *testing.T, diff FieldDiff, field string, kind DiffKind) {
	t.Helper()
	if diff.Field != field || diff.Kind != kind {
		t.Fatalf("diff = %+v, want field=%q kind=%q", diff, field, kind)
	}
}
