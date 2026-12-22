package theme

import "testing"

func TestRecommendedInterfaceFont(t *testing.T) {
	for _, c := range []struct {
		os        string
		available []string
		want      string
	}{
		{"windows", []string{"Arial", "Microsoft YaHei", "Microsoft YaHei UI"}, "Microsoft YaHei UI"},
		{"darwin", []string{"Helvetica", "PingFang SC"}, "PingFang SC"},
		{"linux", []string{"Liberation Sans", "Noto Sans CJK SC"}, "Noto Sans CJK SC"},
		{"windows", []string{"Arial"}, ""},
	} {
		if got := RecommendedInterfaceFont(c.os, c.available); got != c.want {
			t.Fatalf("%s: got %q want %q", c.os, got, c.want)
		}
	}
}
