package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"hopper/internal/config"
)

// RunResult summarizes an external CLI runner execution.
type RunResult struct {
	RunnerID   string   `json:"runner_id"`
	Outputs    []string `json:"outputs"`
	Stdout     string   `json:"stdout,omitempty"`
	ElapsedSec float64  `json:"elapsed_sec"`
}

// Execute runs a configured external CLI runner with safe argv template substitution (zero shell injection).
func Execute(ctx context.Context, spec config.RunnerSpec, params map[string]any, outputDir string) (RunResult, error) {
	if len(spec.Command) == 0 {
		return RunResult{}, fmt.Errorf("runner %q has empty command", spec.ID)
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return RunResult{}, err
	}

	resolved := make(map[string]string, len(params)+4)
	for _, f := range spec.Fields {
		if f.Default != nil {
			resolved[f.Key] = fmt.Sprint(f.Default)
		}
	}
	for k, v := range params {
		if v != nil {
			resolved[k] = fmt.Sprint(v)
		}
	}

	defaultOut := filepath.Join(outputDir, fmt.Sprintf("%s_%d.png", spec.ID, time.Now().Unix()))
	if spec.Category == "audio" {
		defaultOut = filepath.Join(outputDir, fmt.Sprintf("%s_%d.wav", spec.ID, time.Now().Unix()))
	} else if spec.Category == "3d" {
		defaultOut = filepath.Join(outputDir, fmt.Sprintf("%s_%d.glb", spec.ID, time.Now().Unix()))
	} else if spec.Category == "video" {
		defaultOut = filepath.Join(outputDir, fmt.Sprintf("%s_%d.mp4", spec.ID, time.Now().Unix()))
	}
	if strings.TrimSpace(resolved["output"]) == "" {
		resolved["output"] = defaultOut
	}
	resolved["output_dir"] = outputDir

	for _, f := range spec.Fields {
		if f.Required && strings.TrimSpace(resolved[f.Key]) == "" {
			return RunResult{RunnerID: spec.ID}, fmt.Errorf("runner %s missing required field %q", spec.ID, f.Key)
		}
	}

	argv := make([]string, 0, len(spec.Command))
	for _, part := range spec.Command {
		sub := part
		for k, v := range resolved {
			sub = strings.ReplaceAll(sub, "{{"+k+"}}", v)
		}
		argv = append(argv, sub)
	}

	t0 := time.Now()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	hideWindow(cmd)
	if spec.WorkDir != "" {
		cmd.Dir = spec.WorkDir
	}
	env := append([]string{}, os.Environ()...)
	env = append(env, "PYTHONUTF8=1")
	for k, v := range spec.Env {
		env = append(env, k+"="+v)
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	elapsed := float64(int(time.Since(t0).Seconds()*100)) / 100.0
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return RunResult{RunnerID: spec.ID, ElapsedSec: elapsed}, fmt.Errorf("runner %s failed: %s", spec.ID, msg)
	}

	outputs := discoverOutputs(stdout.String(), resolved["output"])
	return RunResult{
		RunnerID:   spec.ID,
		Outputs:    outputs,
		Stdout:     strings.TrimSpace(stdout.String()),
		ElapsedSec: elapsed,
	}, nil
}

func discoverOutputs(stdout, expectedOut string) []string {
	seen := map[string]bool{}
	var out []string
	addIfExists := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			low := strings.ToLower(p)
			if !seen[low] {
				seen[low] = true
				out = append(out, p)
			}
		}
	}

	// Check JSON output (raw or PREFIX:{...}) or OUTPUT: lines
	for _, ln := range strings.Split(stdout, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		jsonCandidate := ""
		if strings.HasPrefix(ln, "{") && strings.HasSuffix(ln, "}") {
			jsonCandidate = ln
		} else if idx := strings.Index(ln, ":{"); idx > 0 && strings.HasSuffix(ln, "}") {
			jsonCandidate = ln[idx+1:]
		}
		if jsonCandidate != "" {
			var m map[string]any
			if json.Unmarshal([]byte(jsonCandidate), &m) == nil {
				for _, k := range []string{"output", "output_path", "path", "file"} {
					if v, ok := m[k].(string); ok {
						addIfExists(v)
					}
				}
				if arr, ok := m["outputs"].([]any); ok {
					for _, item := range arr {
						if s, ok := item.(string); ok {
							addIfExists(s)
						}
					}
				}
			}
		}
		if strings.HasPrefix(ln, "OUTPUT:") {
			addIfExists(strings.TrimPrefix(ln, "OUTPUT:"))
		}
	}
	addIfExists(expectedOut)
	return out
}
