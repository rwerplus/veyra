package logs

import (
	"testing"
	"veyra/internal/api"
)

func TestFilterLogsLevelAndQuery(t *testing.T) {
	rows := []api.LogEntry{
		{Level: "INFO", Source: "daemon", Message: "started"},
		{Level: "fatal", Source: "core", Message: "TLS refused"},
		{Level: "error", Source: "core", Message: "authentication"},
		{Level: "trace", Source: "tun", Message: "route"},
		{Level: "warning", Source: "tun", Message: "route"},
	}
	for _, tc := range []struct {
		level, q string
		want     int
	}{
		{"all", "", 5}, {"error", "", 2}, {"error", " tls ", 1}, {"debug", "", 1}, {"warn", "TUN", 1}, {"all", "core", 2}, {"info", "unmatched", 0},
	} {
		got := filterLogs(rows, tc.level, tc.q)
		if len(got) != tc.want {
			t.Errorf("%+v: got %d", tc, len(got))
		}
	}
}
