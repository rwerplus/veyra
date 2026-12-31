package rulesets

import (
	"context"
	"strings"
	"testing"
)

func TestWhitelistFeedDialects(t *testing.T) {
	want := "applications private reject icloud apple google proxy direct lancidr cncidr telegramcidr"
	var got []string
	for _, p := range Providers() {
		got = append(got, p.Tag)
	}
	if strings.Join(got, " ") != want {
		t.Fatal("unexpected whitelist order", got)
	}
	dir := t.TempDir()
	c, err := update(t.Context(), dir, func(ctx context.Context, tag string) ([]byte, error) {
		b, err := sample(ctx, tag)
		return []byte(strings.ReplaceAll(string(b), "'", "\"")), err
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := c.Search("lancidr", "", 0)
	if err != nil || len(page.Entries) != 1 || page.Entries[0] != "192.0.2.0/24" {
		t.Fatal(page, err)
	}
	for _, item := range []string{`"0.0.0.0/8'`, `"0.0.0.0/8" # comment`, `"0.0.0.0/8" "1"`} {
		if _, _, err := compile("lancidr", []byte("payload:\n  - "+item+"\n")); err == nil {
			t.Fatal("accepted malformed CIDR")
		}
	}
}
