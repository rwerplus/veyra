package storage

import (
	"context"
	"testing"
)

func TestVisualMaterialPresetPersistence(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	s, err := repo.LoadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, preset := range []string{"classic", "modern", "glass", "aurora"} {
		s.VisualStyle = preset
		s.AccentColor = "emerald"
		if err = repo.SaveSettings(ctx, s); err != nil {
			t.Fatal(err)
		}
		loaded, err := repo.LoadSettings(ctx)
		if err != nil || loaded.VisualStyle != preset || loaded.AccentColor != "emerald" {
			t.Fatalf("preset %q not preserved independently of accent: %v", preset, err)
		}
	}
}
