package project

import "testing"

func TestProjectLineage(t *testing.T) {
	store := NewStore(t.TempDir())
	proj, err := store.Create("film-01", "Short Film 01", "Storyboard & assets")
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	ref, err := store.AddAsset(proj.Slug, Asset{
		Kind:  "reference",
		Path:  "ref.png",
		Title: "Location Ref",
	})
	if err != nil {
		t.Fatalf("AddAsset ref failed: %v", err)
	}
	still, err := store.AddAsset(proj.Slug, Asset{
		Kind:          "image",
		Path:          "still.png",
		Title:         "Keyframe 01",
		RecipeID:      "krea2-style-ref",
		SourceAssetID: ref.ID,
		Seed:          42,
	})
	if err != nil {
		t.Fatalf("AddAsset still failed: %v", err)
	}
	video, err := store.AddAsset(proj.Slug, Asset{
		Kind:          "video",
		Path:          "shot01.mp4",
		Title:         "Shot 01 Motion",
		RecipeID:      "minimax-h3-i2v",
		SourceAssetID: still.ID,
	})
	if err != nil {
		t.Fatalf("AddAsset video failed: %v", err)
	}

	lin, err := store.TraceLineage(proj.Slug, video.ID)
	if err != nil {
		t.Fatalf("TraceLineage failed: %v", err)
	}
	if len(lin.Ancestors) != 2 || lin.Ancestors[0].ID != ref.ID || lin.Ancestors[1].ID != still.ID {
		t.Fatalf("unexpected lineage ancestors: %+v", lin.Ancestors)
	}
	stillLin, err := store.TraceLineage(proj.Slug, still.ID)
	if err != nil || len(stillLin.Children) != 1 || stillLin.Children[0].ID != video.ID {
		t.Fatalf("expected still to have video child, got %+v", stillLin.Children)
	}

	renamed, err := store.Rename(proj.Slug, "Autumn Film 01", "Updated desc")
	if err != nil || renamed.Name != "Autumn Film 01" || renamed.Description != "Updated desc" {
		t.Fatalf("Rename failed: %+v err=%v", renamed, err)
	}
	if err := store.Delete(proj.Slug); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := store.Get(proj.Slug); err == nil {
		t.Fatalf("expected deleted project to be missing")
	}
}
