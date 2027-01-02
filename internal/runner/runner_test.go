package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hopper/internal/config"
)

// TestHelperProcess acts as a cross-platform fake CLI runner when invoked with GO_WANT_HELPER_PROCESS=1.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	args := os.Args
	idx := 0
	for i, a := range args {
		if a == "--" {
			idx = i + 1
			break
		}
	}
	received := args[idx:]
	// Create output file if --out is present so discoverOutputs confirms it exists.
	for i := 0; i+1 < len(received); i++ {
		if received[i] == "--out" {
			if err := os.WriteFile(received[i+1], []byte("ok"), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(2)
			}
		}
	}
	b, _ := json.Marshal(received)
	fmt.Println("ARGV:" + string(b))
	os.Exit(0)
}

func helperCommand(templateArgs ...string) []string {
	base := []string{os.Args[0], "-test.run=TestHelperProcess", "--"}
	return append(base, templateArgs...)
}

func TestExecuteSubstitutesTemplatesAndOutput(t *testing.T) {
	outDir := t.TempDir()
	spec := config.RunnerSpec{
		ID:       "fake-upscale",
		Name:     "Fake Upscaler",
		Category: "upscale",
		Command:  helperCommand("--input", "{{input}}", "--scale", "{{scale}}", "--out", "{{output}}", "--dir", "{{output_dir}}"),
		Env:      map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
		Fields: []config.RunnerField{
			{Key: "input", Label: "Input", Type: "image", Required: true},
			{Key: "scale", Label: "Scale", Type: "integer", Default: 2},
		},
	}

	res, err := Execute(context.Background(), spec, map[string]any{
		"input": "C:\\samples\\still.png",
	}, outDir)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if len(res.Outputs) != 1 || filepath.Dir(res.Outputs[0]) != outDir || !strings.HasSuffix(res.Outputs[0], ".png") {
		t.Fatalf("unexpected discovered outputs: %+v", res.Outputs)
	}
	var argv []string
	raw := strings.TrimPrefix(res.Stdout, "ARGV:")
	if err := json.Unmarshal([]byte(raw), &argv); err != nil {
		t.Fatalf("failed to parse helper argv JSON %q: %v", res.Stdout, err)
	}
	if len(argv) != 8 || argv[0] != "--input" || argv[1] != "C:\\samples\\still.png" || argv[2] != "--scale" || argv[3] != "2" || argv[5] != res.Outputs[0] || argv[7] != outDir {
		t.Fatalf("unexpected substituted argv: %#v", argv)
	}
}

func TestExecuteNoShellInjection(t *testing.T) {
	outDir := t.TempDir()
	marker := filepath.Join(outDir, "pwned.txt")
	malicious := fmt.Sprintf("a.png && echo x > %s | $(touch %s); `whoami`", marker, marker)

	spec := config.RunnerSpec{
		ID:       "safe-runner",
		Category: "audio",
		Command:  helperCommand("--text", "{{prompt}}", "--out", "{{output}}"),
		Env:      map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
		Fields: []config.RunnerField{
			{Key: "prompt", Type: "text", Required: true},
		},
	}

	res, err := Execute(context.Background(), spec, map[string]any{"prompt": malicious}, outDir)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("shell injection marker file was created!")
	}
	if len(res.Outputs) != 1 || !strings.HasSuffix(res.Outputs[0], ".wav") {
		t.Fatalf("expected audio category default .wav output, got %+v", res.Outputs)
	}
	var argv []string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(res.Stdout, "ARGV:")), &argv); err != nil {
		t.Fatalf("parse argv failed: %v", err)
	}
	if argv[0] != "--text" || argv[1] != malicious {
		t.Fatalf("expected literal untokenized argument, got %#v", argv)
	}
}

func TestExecuteMissingRequiredFieldAndEmptyCommand(t *testing.T) {
	outDir := t.TempDir()

	if _, err := Execute(context.Background(), config.RunnerSpec{ID: "empty"}, nil, outDir); err == nil {
		t.Fatalf("expected error for empty command")
	}

	spec := config.RunnerSpec{
		ID:       "req-runner",
		Category: "3d",
		Command:  helperCommand("--image", "{{input_image}}", "--out", "{{output}}"),
		Env:      map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
		Fields: []config.RunnerField{
			{Key: "input_image", Type: "image", Required: true},
		},
	}
	if _, err := Execute(context.Background(), spec, map[string]any{}, outDir); err == nil || !strings.Contains(err.Error(), "input_image") {
		t.Fatalf("expected missing required field error mentioning input_image, got %v", err)
	}
	if _, err := Execute(context.Background(), spec, map[string]any{"input_image": "   "}, outDir); err == nil || !strings.Contains(err.Error(), "input_image") {
		t.Fatalf("expected whitespace required field error mentioning input_image, got %v", err)
	}
}
