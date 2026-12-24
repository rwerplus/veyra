package reactshell

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"veyra/internal/core/drivers/mihomo"
	"veyra/internal/core/overlayjs"
	"veyra/internal/parser"
	"veyra/internal/storage"
)

func TestBuiltInMihomoDraftAndLiveTargets(t *testing.T) {
	p, err := parser.ParseLink("vless://11111111-1111-1111-1111-111111111111@192.0.2.1:443?type=tcp&security=reality&sni=example.com&fp=chrome&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=abcd&spx=%2F&flow=xtls-rprx-vision&encryption=none#demo")
	if err != nil {
		t.Fatal(err)
	}
	p.ID = 12
	other := *p
	other.ConfigJSON = strings.Replace(other.ConfigJSON, `"network":"tcp"`, `"network":"xhttp"`, 1)
	draft, err := realityDraft([]storage.Profile{*p, other})
	if err != nil || draft.Included != 1 || draft.Skipped != 1 || strings.Contains(draft.Config, "raw_uri") {
		t.Fatal("unexpected draft", err)
	}
	r := overlayjs.Request{Config: json.RawMessage(draft.Config), Script: overlayjs.BuiltinMihomo, Trusted: true, ProfileName: "mihomo"}
	input, _ := json.Marshal(r)
	var out bytes.Buffer
	if code := overlayjs.ServeWorker(bytes.NewReader(input), &out); code != 0 {
		t.Fatal("script failed")
	}
	var reply struct {
		Config json.RawMessage
		Error  string
	}
	if err = json.Unmarshal(out.Bytes(), &reply); err != nil || reply.Error != "" {
		t.Fatal("invalid script result", reply.Error)
	}
	var cfg struct {
		Mode      string
		Rules     []string
		Providers map[string]any `json:"rule-providers"`
		DNS       map[string]any
	}
	if err = json.Unmarshal(reply.Config, &cfg); err != nil || cfg.Mode != "rule" || len(cfg.Rules) != 21 || len(cfg.Providers) != 13 || cfg.DNS["enable"] != true || cfg.DNS["listen"] != nil {
		t.Fatal("incomplete preset")
	}
	groups, err := mihomo.RuleGroupNames(reply.Config)
	if err != nil || len(groups) != 14 {
		t.Fatal("missing groups", err)
	}
	assigned, err := mihomo.AssignRule(reply.Config, "domain", "sample.invalid", "谷歌服务")
	if err != nil || !bytes.Contains(assigned, []byte("DOMAIN,sample.invalid,谷歌服务")) {
		t.Fatal("native group assignment", err)
	}
	prepare := func(raw []byte) error {
		_, err := mihomo.Prepare(raw, 2080, 2100, "validation-fixture-not-user-secret")
		return err
	}
	if err = prepare(assigned); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{
		{"https://fastly.jsdelivr.net/gh/Loyalsoldier/", "https://127.0.0.1/"}, {"./rulesets/loyalsoldier/", "../"},
		{"RULE-SET,icloud,", "RULE-SET,missing,"}, {"86400", "1"}, {"applications.txt", "other.txt"},
	} {
		changed := bytes.Replace(reply.Config, []byte(pair[0]), []byte(pair[1]), 1)
		if bytes.Equal(changed, reply.Config) || prepare(changed) == nil {
			t.Fatal("accepted modified rule collection", pair[0])
		}
	}
}
