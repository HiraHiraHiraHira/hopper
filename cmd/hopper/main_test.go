package main

import (
	"reflect"
	"testing"
)

func TestSplitImportArgs(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		wantSrc   string
		wantFlags []string
	}{
		{
			name:      "positional first",
			args:      []string{"model.safetensors", "--root", "D:\\Models", "--trash-source"},
			wantSrc:   "model.safetensors",
			wantFlags: []string{"--root", "D:\\Models", "--trash-source"},
		},
		{
			name:      "value flags before positional",
			args:      []string{"--root", "D:\\Models", "--subdir", "checkpoints", "model.safetensors", "--json"},
			wantSrc:   "model.safetensors",
			wantFlags: []string{"--root", "D:\\Models", "--subdir", "checkpoints", "--json"},
		},
		{
			name:      "equals syntax and bool flag before positional",
			args:      []string{"--trash-source", "--conflict=overwrite", "flow.json"},
			wantSrc:   "flow.json",
			wantFlags: []string{"--trash-source", "--conflict=overwrite"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotSrc, gotFlags := splitImportArgs(tc.args)
			if gotSrc != tc.wantSrc {
				t.Fatalf("src=%q, want %q", gotSrc, tc.wantSrc)
			}
			if !reflect.DeepEqual(gotFlags, tc.wantFlags) {
				t.Fatalf("flags=%v, want %v", gotFlags, tc.wantFlags)
			}
		})
	}
}
