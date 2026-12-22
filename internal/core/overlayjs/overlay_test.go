package overlayjs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func request(script string) Request {
	return Request{Trusted: true, Config: json.RawMessage(`{"proxy-groups":[{"name":"Proxy","type":"select","proxies":["DIRECT"]}],"rules":["MATCH,Proxy"],"unknown":{"value":0.125}}`), Script: script, ProfileName: "Synthetic"}
}
func TestTrustedOverlayTransform(t *testing.T) {
	req := request(`function main(config, profileName) {
  if (profileName !== "Synthetic") throw Error("bad name");
  config.rules.unshift("DOMAIN,example.invalid,DIRECT");
  config["proxy-groups"][0].proxies.push("REJECT");
  config.unknown.label = profileName;
  return config;
 }`)
	old := append([]byte(nil), req.Config...)
	raw, err := runEngine(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(req.Config, old) {
		t.Fatal("input mutated")
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	r := v["rules"].([]any)
	if len(r) != 2 || r[0] != "DOMAIN,example.invalid,DIRECT" || r[1] != "MATCH,Proxy" {
		t.Fatal("script did not edit rules")
	}
	groups := v["proxy-groups"].([]any)
	members := groups[0].(map[string]any)["proxies"].([]any)
	if len(members) != 2 || members[1] != "REJECT" || v["unknown"].(map[string]any)["label"] != "Synthetic" {
		t.Fatal("script result lost")
	}
}
func TestScriptNoHostAPIs(t *testing.T) {
	raw, err := runEngine(context.Background(), request(`function main(config) {
   for (const key of ["require", "process", "fetch", "XMLHttpRequest", "WebSocket", "setTimeout", "setInterval", "Deno", "Bun", "os", "fs"]) {
     if (typeof globalThis[key] !== "undefined") throw Error("host access");
   }
   console.log("synthetic");
   return config;
 }
 //# sourceMappingURL=file:///does-not-exist-overlay-source-map.json`))
	if err != nil || len(raw) == 0 {
		t.Fatalf("host API or source map leak: %v", err)
	}
}
func TestInvalidOutputAndExceptions(t *testing.T) {
	outputCases := []string{
		"function main(c){return null;}",
		"function main(c){return [];}",
		"function main(c){return 1;}",
		"function main(c){return {bad:undefined}}",
		"function main(c){return {bad:NaN}}",
		"function main(c){return {bad:Infinity}}",
		"function main(c){return {bad:-0}}",
		"function main(c){return {bad:9007199254740992}}",
		"function main(c){return {bad:()=>1}}",
		"function main(c){return {bad:Symbol('x')}}",
		"function main(c){const q={};q.self=q;return q}",
		"function main(c){return {get x(){return 1}}}",
		"function main(c){return {x:[,1]}}",
		"function main(c){return {x:new Date()}}",
		"function main(c){return Promise.resolve(c)}",
		"function main(c){return {toJSON(){return c}}}",
		"function main(c){return {x:'\\ud800'}}",
		"function main(c){return {Name:1,name:2}}",
	}
	for i, s := range outputCases {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		b, e := runEngine(ctx, request(s))
		cancel()
		if !errors.Is(e, ErrOutput) || b != nil {
			t.Fatalf("invalid output fixture %d accepted or wrong error: %v", i, e)
		}
	}
	for _, s := range []string{"function main(", "function notMain(c){return c}", "function main(c){throw Error('SENSITIVE TEST VALUE')}", "function main(c){function f(){return f()}return f()}"} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, e := runEngine(ctx, request(s))
		cancel()
		if !errors.Is(e, ErrScript) {
			t.Fatalf("invalid script accepted or wrong error: %v", e)
		}
		if strings.Contains(e.Error(), "SENSITIVE") {
			t.Fatal("secret leaked in error")
		}
	}
}
func TestInputAndTrustValidation(t *testing.T) {
	req := request("function main(c){ return c }")
	req.Trusted = false
	if _, err := runEngine(context.Background(), req); !errors.Is(err, ErrTrustRequired) {
		t.Fatal("untrusted script accepted")
	}
	req.Trusted = true
	for _, raw := range []string{
		`[]`, `{}` + "{}", `{"x":1,"x":2}`, `{"x":1,"X":2}`,
		`{"x":9007199254740993}`, `{"x":0.12345678901234567890}`, `{"x":1e400}`, `{"x":"\ud800"}`,
	} {
		req.Config = json.RawMessage(raw)
		if _, err := runEngine(context.Background(), req); !errors.Is(err, ErrInput) {
			t.Fatalf("unsafe input accepted: %v", err)
		}
	}
	req.Config = json.RawMessage(`{"n":9007199254740991,"m":0.1,"t":"\ud83d\ude00"}`)
	if out, err := runEngine(context.Background(), req); err != nil || len(out) == 0 {
		t.Fatalf("valid safe JSON rejected: %v", err)
	}
}
func TestInterruptInfiniteLoop(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := runEngine(ctx, request("function main(c){for(;;){}}")); !errors.Is(err, ErrTimeout) {
		t.Fatalf("interrupt did not reject: %v", err)
	}
}
func TestWorkerProcess(t *testing.T) {
	if os.Getenv("OVERLAY_TEST_HELPER") != "yes" {
		return
	}
	os.Exit(ServeWorker(os.Stdin, os.Stdout))
}
func TestStalledWorkerProcess(t *testing.T) {
	if os.Getenv("OVERLAY_TEST_HELPER") != "yes" {
		return
	}
	time.Sleep(time.Minute)
	os.Exit(3)
}
func TestWorkerPreviewAndParentCancellation(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	req := request("function main(c){ c.rules.push('DOMAIN,probe.invalid,REJECT'); return c }")
	env := append(workerEnv(), "OVERLAY_TEST_HELPER=yes")
	out, err := previewCommand(context.Background(), req, binary, []string{"-test.run=^TestWorkerProcess$"}, env)
	if err != nil || !bytes.Contains(out, []byte("probe.invalid")) {
		t.Fatalf("isolated worker preview failed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := previewCommand(ctx, req, binary, []string{"-test.run=^TestStalledWorkerProcess$"}, env); !errors.Is(err, ErrTimeout) {
		t.Fatalf("stalled worker was not stopped: %v", err)
	}
}
func TestWorkerRejectsDuplicateTrustFlag(t *testing.T) {
	// This uses a child process in normal execution. Validate malformed wire
	// directly instead of altering the parent test process's GC memory target.
	raw := []byte(`{"trusted":false,"trusted":true,"config":{},"script":"function main(c){return c}"}`)
	if err := validateJSON(raw, maxWireBytes, false); err == nil {
		t.Fatal("duplicate trust flag accepted")
	}
}
