package rulesets

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sample(_ context.Context, tag string) ([]byte, error) {
	value := "'+." + tag + ".example'"
	if strings.HasSuffix(tag, "cidr") {
		value = "'192.0.2.0/24'"
	}
	if tag == "applications" {
		value = "PROCESS-NAME,demo.exe"
	}
	return []byte("payload:\n  - " + value + "\n"), nil
}

func TestCacheTransactionAndMatch(t *testing.T) {
	dir := t.TempDir()
	c, err := update(t.Context(), dir, sample)
	if err != nil {
		t.Fatal(err)
	}
	again, err := update(t.Context(), dir, sample)
	if err != nil || c.Directory != again.Directory {
		t.Fatal("unexpected change", err)
	}
	for _, bad := range []string{"", "<html>bad</html>", "payload:\n", "payload:\n  - '+.ok.test'\n  - {rule: reject}\n"} {
		_, err = update(t.Context(), dir, func(ctx context.Context, tag string) ([]byte, error) {
			if tag == "direct" {
				return []byte(bad), nil
			}
			return sample(ctx, tag)
		})
		if err == nil {
			t.Fatal("accepted invalid data")
		}
	}
	_, err = update(t.Context(), dir, func(context.Context, string) ([]byte, error) { return nil, errors.New("offline") })
	if err == nil {
		t.Fatal("ignored failure")
	}
	cached, err := Load(dir)
	if err != nil || cached.Directory != c.Directory {
		t.Fatal("lost working cache", err)
	}
	if !cached.Match("direct", "a.direct.example", netip.Addr{}, "") || cached.Match("direct", "notdirect.example", netip.Addr{}, "") ||
		!cached.Match("cncidr", "", netip.MustParseAddr("192.0.2.23"), "") || !cached.Match("applications", "", netip.Addr{}, "demo.exe") {
		t.Fatal("incorrect compiled matcher")
	}
	if page, err := cached.Search("direct", "DIRECT", 0); err != nil || page.Total != 1 || page.Entries[0] != "+.direct.example" {
		t.Fatal(page, err)
	}
	if _, err := cached.Search("../direct", "", 0); err == nil {
		t.Fatal("allowed path")
	}
	if err := os.WriteFile(filepath.Join(c.Directory, "direct.srs"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("accepted damaged binary")
	}
	repaired, err := update(t.Context(), dir, sample)
	if err != nil || repaired.Directory == c.Directory {
		t.Fatal("failed to replace damaged files", err)
	}
}

func TestReleaseFeed(t *testing.T) {
	dir := os.Getenv("VELORA_TEST_RULE_DIRECTORY")
	if dir == "" {
		t.Skip("requires explicit rule output directory")
	}
	c, err := Update(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, p := range Providers() {
		total += c.Count(p.Tag)
		t.Log(p.Tag, c.Count(p.Tag))
	}
	t.Log("total", total)
	if _, err := Load(dir); err != nil {
		t.Fatal(err)
	}
}
