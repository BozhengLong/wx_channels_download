package example

import (
	"encoding/json"
	"os"
	"testing"
)

func TestLoad(t *testing.T) {
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(originalDir); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})

	data, err := Load("mp/260728/article.json")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	var fixture struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if fixture.Title == "" {
		t.Fatal("fixture title is empty")
	}
}

func TestLoadRejectsInvalidPath(t *testing.T) {
	if _, err := Load("../article.json"); err == nil {
		t.Fatal("Load accepted a path outside scraper_examples")
	}
}
