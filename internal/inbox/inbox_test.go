package inbox

import "testing"

func TestInboxLifecycle(t *testing.T) {
	store := NewStore(t.TempDir())
	item, err := store.Push(Item{
		Title:       "Editorial Hero Concept",
		From:        "agent:harness",
		RecipeID:    "krea2-turbo-int8",
		ProjectSlug: "campaign-a",
		Note:        "Suggested 3:4 framing with soft window light.",
		Params:      map[string]any{"prompt": "architectural portrait", "steps": 10},
	})
	if err != nil {
		t.Fatalf("Push failed: %v", err)
	}
	if item.Status != "pending" || store.PendingCount() != 1 {
		t.Fatalf("expected 1 pending item, got status=%s count=%d", item.Status, store.PendingCount())
	}

	updated, err := store.UpdateParams(item.ID, map[string]any{"prompt": "refined portrait", "steps": 12}, "campaign-b")
	if err != nil || updated.ProjectSlug != "campaign-b" {
		t.Fatalf("UpdateParams failed: %v", err)
	}

	done, err := store.SetStatus(item.ID, "done", "job_123", []string{"out.png"}, "")
	if err != nil || done.Status != "done" || len(done.OutputPaths) != 1 {
		t.Fatalf("SetStatus failed: %v", err)
	}
	if store.PendingCount() != 0 {
		t.Fatalf("expected 0 pending after done")
	}
}
