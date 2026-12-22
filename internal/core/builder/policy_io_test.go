package builder

import (
	"encoding/json"
	"strings"
	"testing"

	"veyra/internal/parser"
	"veyra/internal/storage"
)

func TestVisualGroupJSONAllOptions(t *testing.T) {
	n, err := parser.ParseLink("socks5://127.0.0.1:1080#Demo")
	if err != nil {
		t.Fatal(err)
	}
	n.ID = 12
	nodes := []storage.Profile{*n}
	raw := []byte(`[{"type":"urltest","tag":"测速","outbounds":["node-12","direct"],"url":"https://example.com/generate_204","interval":"3m","tolerance":42,"idle_timeout":"15m","interrupt_exist_connections":true},{"type":"selector","tag":"选择","outbounds":["测速","node-12"],"default":"测速","interrupt_exist_connections":false}]`)
	p, err := ImportPolicyJSON(raw, storage.PolicyDocument{}, nodes)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ExportGroupJSON(p, nodes)
	if err != nil {
		t.Fatal(err)
	}
	var groups []map[string]any
	if err = json.Unmarshal(out, &groups); err != nil {
		t.Fatal(err)
	}
	if groups[0]["url"] != "https://example.com/generate_204" || groups[0]["interval"] != "3m" || groups[0]["tolerance"] != float64(42) || groups[0]["idle_timeout"] != "15m" || groups[0]["interrupt_exist_connections"] != true || groups[1]["default"] != "测速" {
		t.Fatalf("字段丢失: %s", out)
	}
	if _, err = ImportPolicyJSON([]byte(`{"type":"selector","tag":"invalid","outbounds":["node-12"],"unknown":true}`), p, nodes); err == nil {
		t.Fatal("unknown field silently ignored")
	}
	if _, err = ImportPolicyJSON([]byte(`[{"type":"selector","tag":"A","outbounds":["B"]},{"type":"selector","tag":"B","outbounds":["A"]}]`), p, nodes); err == nil || !strings.Contains(err.Error(), "循环") {
		t.Fatalf("循环引用未被拦截: %v", err)
	}
}
