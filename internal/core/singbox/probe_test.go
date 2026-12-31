package singbox

import (
	"testing"

	"veyra/internal/core/builder"
	"veyra/internal/storage"
)

func TestProbeInterfaceFollowsManagedTUN(t *testing.T) {
	raw, err := builder.Build(builder.BuildInput{
		Profile:  &storage.Profile{Protocol: "socks", Address: "192.0.2.5", Port: 1080, ConfigJSON: "{}"},
		Settings: storage.DefaultSettings(),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, active := range []bool{false, true, false} {
		opts, err := probeOptions(t.Context(), raw, active)
		if err != nil {
			t.Fatal(err)
		}
		if len(opts.Inbounds) != 0 || opts.Route == nil || opts.Route.AutoDetectInterface != active ||
			opts.Route.Final != "proxy" || opts.Route.DefaultInterface != "" || opts.Outbounds[0].Tag != "proxy" {
			t.Fatalf("invalid isolated probe route, active=%t", active)
		}
	}
	original, err := builder.ParseAndValidate(t.Context(), raw)
	if err != nil || len(original.Inbounds) != 1 || original.Route.AutoDetectInterface {
		t.Fatal("probe changed the source configuration")
	}
}
