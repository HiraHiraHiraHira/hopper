package recipes

import (
	"embed"

	"hopper/internal/workflow"
)

//go:embed */schema.json */workflow_api.json
var builtinFS embed.FS

// LoadBuiltin returns all portable built-in ComfyUI recipes bundled in the binary.
func LoadBuiltin() ([]workflow.Recipe, error) {
	return workflow.LoadFromFS(builtinFS)
}
