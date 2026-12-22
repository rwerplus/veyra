package storage

import (
	"context"
	"testing"
)

func TestInterfaceFontDefaultAndPersistence(t *testing.T) {
	ctx := context.Background()
	repo, e := Open(ctx, ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer repo.Close()
	s, e := repo.LoadSettings(ctx)
	if e != nil || s.UIFontMode != "system" || s.UIFontFamily != "" {
		t.Fatalf("default system typeface not preserved: %v", e)
	}
	s.UIFontMode = "custom"
	s.UIFontFamily = "思源黑体 SC"
	s.TextScalePercent = 140
	if e = repo.SaveSettings(ctx, s); e != nil {
		t.Fatal(e)
	}
	r, e := repo.LoadSettings(ctx)
	if e != nil || r.UIFontMode != "custom" || r.UIFontFamily != s.UIFontFamily || r.TextScalePercent != 140 {
		t.Fatalf("typeface preferences changed: %v", e)
	}
	s.UIFontFamily = "bad;url(https://invalid.test)"
	if e = repo.SaveSettings(ctx, s); e == nil {
		t.Fatal("CSS or remote URL was accepted as font family")
	}
	r, e = repo.LoadSettings(ctx)
	if e != nil || r.UIFontFamily != "思源黑体 SC" {
		t.Fatal("invalid typeface changed persisted settings")
	}
	s = r
	s.UIFontMode = "system"
	s.UIFontFamily = ""
	if e = repo.SaveSettings(ctx, s); e != nil {
		t.Fatal(e)
	}
	r, e = repo.LoadSettings(ctx)
	if e != nil || r.UIFontMode != "system" || r.UIFontFamily != "" {
		t.Fatal("could not restore system default")
	}
}
