package wxchannels

import (
	"reflect"
	"testing"

	"wx_channel/internal/pipeline"
)

func TestPostProcessPipelineUsesSuffixForMP3Conversion(t *testing.T) {
	tests := []struct {
		name              string
		config            map[string]any
		expectedNodes     int
		expectedAfterRoot []string
	}{
		{
			name:              "suffix with dot",
			config:            map[string]any{"suffix": ".mp3"},
			expectedNodes:     3,
			expectedAfterRoot: []string{"convert_mp3"},
		},
		{
			name:              "suffix without dot",
			config:            map[string]any{"suffix": "mp3"},
			expectedNodes:     3,
			expectedAfterRoot: []string{"convert_mp3"},
		},
		{
			name:              "other suffix",
			config:            map[string]any{"suffix": ".mp4"},
			expectedNodes:     2,
			expectedAfterRoot: []string{"finalize"},
		},
		{
			name:              "legacy flags are ignored",
			config:            map[string]any{"convert_mp3": true, "upload_cloud": true},
			expectedNodes:     2,
			expectedAfterRoot: []string{"finalize"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pc := pipeline.NewContext()
			pc.Values["config"] = test.config

			got := (&handler{}).PostProcessPipeline(pc)

			if len(got.Nodes) != test.expectedNodes {
				t.Fatalf("node count = %d, want %d", len(got.Nodes), test.expectedNodes)
			}
			if !reflect.DeepEqual(got.Nodes["decrypt"].NextNodes, test.expectedAfterRoot) {
				t.Fatalf("decrypt next nodes = %#v, want %#v", got.Nodes["decrypt"].NextNodes, test.expectedAfterRoot)
			}
			if _, exists := got.Nodes["upload_cloud"]; exists {
				t.Fatal("upload_cloud node should not be present")
			}
		})
	}
}
