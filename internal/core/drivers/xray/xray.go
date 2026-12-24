// Package xray prepares a constrained native Xray client configuration.
// Its only listener is the supervisor-managed loopback SOCKS/HTTP endpoint;
// the Xray API is deliberately unavailable.
package xray

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	MaxConfigBytes             = 1 << 20
	InboundTag                 = "veyra-xray"
	SupportsHTTPProxy          = true
	SupportsSOCKS5             = true
	SupportsController         = false
	SupportsTrafficStats       = false
	SupportsConnectionTracking = false
	SupportsClashModes         = false
	SupportsProxyGroups        = false
)

// Prepare preserves native outbound and routing objects, not a conversion from
// another core. Only the single managed inbound and safe log settings are
// normalized. Other listeners and any control API or external config are rejected.
func Prepare(raw []byte, mixedPort int, controllerPort int, secret string) ([]byte, error) {
	return prepare(raw, mixedPort, controllerPort, secret, "")
}

// PrepareBoundProfile is reserved for a validated adapter chosen in local settings.
// Native documents and subscription fields still cannot provide socket options.
func PrepareBoundProfile(raw []byte, port, controller int, iface string) ([]byte, error) {
	if !safeTag(iface) {
		return nil, errors.New("invalid profile interface")
	}
	return prepare(raw, port, controller, "", iface)
}

func prepare(raw []byte, mixedPort int, controllerPort int, secret, iface string) ([]byte, error) {
	if mixedPort < 1 || mixedPort > 65535 {
		return nil, errors.New("invalid Xray mixed port")
	}
	if controllerPort < 0 || controllerPort > 65535 || controllerPort == mixedPort {
		return nil, errors.New("invalid reserved controller port")
	}
	// Xray's native gRPC control API is not exposed. Never copy secret into JSON.
	_ = secret
	if len(raw) == 0 || len(raw) > MaxConfigBytes || !utf8.Valid(raw) {
		return nil, errors.New("Xray config is empty, exceeds 1 MiB or is not valid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, err := readValue(dec, 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("Xray config must contain exactly one JSON object")
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("Xray config must be a JSON object")
	}
	for k, val := range obj {
		switch k {
		case "outbounds", "routing", "dns", "policy", "fakeDns", "fakedns", "inbounds", "log":
			if val == nil {
				return nil, fmt.Errorf("null Xray top-level field is not supported")
			}
		default:
			return nil, errors.New("unsupported Xray top-level field: only outbounds, routing, dns, policy, fakeDns, inbounds and log are permitted")
		}
	}
	// Go/Xray treats fakeDns/fakedns case-insensitively; duplicate keys already rejected.
	tag, settings, err := managedInbound(obj["inbounds"], mixedPort)
	if err != nil {
		return nil, err
	}
	out, ok := obj["outbounds"].([]any)
	if !ok || len(out) == 0 {
		return nil, errors.New("Xray requires at least one native outbound")
	}
	tags := map[string]bool{tag: true}
	for _, entry := range out {
		o, ok := entry.(map[string]any)
		if !ok {
			return nil, errors.New("each Xray outbound must be an object")
		}
		for k := range o {
			switch k {
			case "protocol", "sendThrough", "tag", "settings", "streamSettings", "proxySettings", "mux", "targetStrategy":
			default:
				return nil, errors.New("unsupported Xray outbound field")
			}
		}
		proto, ok := o["protocol"].(string)
		if !ok {
			return nil, errors.New("Xray outbound protocol is required")
		}
		switch proto {
		case "freedom", "direct", "blackhole", "block", "socks", "http", "vless", "vmess", "trojan", "shadowsocks", "dns":
		default:
			return nil, errors.New("unsupported Xray outbound protocol (servers, loopback, TUN and WireGuard are not accepted)")
		}
		if t, exists := o["tag"]; exists {
			name, ok := t.(string)
			if !ok || !safeTag(name) || tags[name] {
				return nil, errors.New("Xray tags must be nonempty and unique")
			}
			tags[name] = true
		}
		if err := rejectUnsafe(o); err != nil {
			return nil, err
		}
	}
	for _, key := range []string{"routing", "dns", "policy", "fakeDns", "fakedns"} {
		if val, present := obj[key]; present {
			if key != "fakeDns" && key != "fakedns" {
				if _, ok := val.(map[string]any); !ok {
					return nil, errors.New("Xray routing, dns and policy must be objects")
				}
			}
			if err := rejectUnsafe(val); err != nil {
				return nil, err
			}
		}
	}
	if routing, ok := obj["routing"].(map[string]any); ok {
		if val, exists := routing["rules"]; exists {
			rules, ok := val.([]any)
			if !ok {
				return nil, errors.New("Xray routing.rules must be an array")
			}
			for _, r := range rules {
				rule, ok := r.(map[string]any)
				if !ok {
					return nil, errors.New("Xray routing rule must be an object")
				}
				if ref, exists := rule["inboundTag"]; exists {
					refs, ok := ref.([]any)
					if !ok || len(refs) == 0 {
						return nil, errors.New("Xray routing.inboundTag must be a nonempty array")
					}
					for _, t := range refs {
						if t != tag {
							return nil, errors.New("Xray routing references an inbound not managed by Velora")
						}
					}
				}
			}
		}
	}
	log, err := safeLog(obj["log"])
	if err != nil {
		return nil, err
	}
	if iface != "" {
		o, _ := out[0].(map[string]any)
		stream, _ := o["streamSettings"].(map[string]any)
		if len(obj) != 1 || len(out) != 1 || o["protocol"] != "vless" || o["tag"] != "proxy" || stream == nil || (stream["network"] != "xhttp" && stream["network"] != "raw") {
			return nil, errors.New("expected one managed VLESS transport")
		}
		// Inject only after rejectUnsafe has checked the entire user input.
		stream["sockopt"] = map[string]any{"interface": iface}
		// The trusted sing-box relay needs SOCKS5 UDP for TUN. Keep it loopback only.
		settings["settings"].(map[string]any)["udp"] = true
	}
	obj["log"] = log
	obj["inbounds"] = []any{settings}
	return json.MarshalIndent(obj, "", "  ")
}

func safeTag(s string) bool {
	return strings.TrimSpace(s) == s && s != "" && len(s) <= 256 && !strings.ContainsAny(s, "\r\n\x00")
}

func managedInbound(v any, port int) (string, map[string]any, error) {
	tag := InboundTag
	inbound := map[string]any{"protocol": "socks", "listen": "127.0.0.1", "port": port, "tag": tag, "settings": map[string]any{"auth": "noauth", "udp": false, "ip": "127.0.0.1"}}
	if v == nil {
		return tag, inbound, nil
	}
	items, ok := v.([]any)
	if !ok || len(items) > 1 {
		return "", nil, errors.New("only one local mixed Xray inbound is supported; remove additional inbounds explicitly")
	}
	if len(items) == 0 {
		return tag, inbound, nil
	}
	o, ok := items[0].(map[string]any)
	if !ok {
		return "", nil, errors.New("invalid Xray inbound")
	}
	for k := range o {
		switch k {
		case "protocol", "listen", "port", "tag", "settings", "sniffing":
		default:
			return "", nil, errors.New("unsupported Xray inbound field; streamSettings and custom listeners are not allowed")
		}
	}
	proto, ok := o["protocol"].(string)
	if !ok || (proto != "socks" && proto != "mixed") {
		return "", nil, errors.New("Xray native editor accepts only one socks/mixed client inbound")
	}
	if listen, exists := o["listen"]; exists && listen != "127.0.0.1" {
		return "", nil, errors.New("Xray listener must be explicit IPv4 loopback 127.0.0.1")
	}
	if p, exists := o["port"]; exists {
		n, ok := p.(json.Number)
		if !ok {
			return "", nil, errors.New("Xray inbound port must be a single integer")
		}
		i, e := strconv.Atoi(n.String())
		if e != nil || i < 1 || i > 65535 {
			return "", nil, errors.New("Xray inbound port must be a single valid integer")
		}
	}
	if t, exists := o["tag"]; exists {
		name, ok := t.(string)
		if !ok || !safeTag(name) {
			return "", nil, errors.New("invalid Xray inbound tag")
		}
		tag = name
		inbound["tag"] = name
	}
	if val, exists := o["settings"]; exists {
		conf, ok := val.(map[string]any)
		if !ok {
			return "", nil, errors.New("invalid Xray inbound settings")
		}
		for k, value := range conf {
			switch k {
			case "auth":
				if value != "noauth" {
					return "", nil, errors.New("authenticated Xray inbound cannot be normalized safely")
				}
			case "udp":
				if value != false {
					return "", nil, errors.New("Xray UDP inbound is not supported in this version")
				}
			case "ip":
				if value != "127.0.0.1" {
					return "", nil, errors.New("Xray UDP address must be loopback")
				}
			case "userLevel":
				level, ok := value.(json.Number)
				if !ok || level.String() != "0" {
					return "", nil, errors.New("nonzero Xray inbound userLevel is not supported")
				}
				inbound["settings"].(map[string]any)["userLevel"] = value
			default:
				return "", nil, errors.New("unsupported Xray inbound setting (authentication accounts and arbitrary settings are rejected)")
			}
		}
	}
	if sniff, exists := o["sniffing"]; exists {
		s, ok := sniff.(map[string]any)
		if !ok {
			return "", nil, errors.New("invalid Xray sniffing")
		}
		for k := range s {
			switch k {
			case "enabled", "destOverride", "domainsExcluded", "ipsExcluded", "metadataOnly", "routeOnly":
			default:
				return "", nil, errors.New("unsupported Xray sniffing field")
			}
		}
		if err := rejectUnsafe(s); err != nil {
			return "", nil, err
		}
		inbound["sniffing"] = sniff
	}
	return tag, inbound, nil
}

// Do not accept options that can read arbitrary files, execute code, enable OS
// listeners/transparent sockets or bypass TLS validation. Native Xray performs
// protocol-specific validation again through run -test before runtime launch.
func rejectUnsafe(v any) error {
	switch v := v.(type) {
	case map[string]any:
		for k, item := range v {
			canonical := strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(k))
			if canonical == "network" {
				if s, ok := item.(string); ok {
					n := strings.ToLower(s)
					if strings.Contains(n, "unix") || strings.Contains(n, "socket") {
						return errors.New("Xray Unix socket transport is not allowed")
					}
				}
			}
			if canonical == "address" || canonical == "server" {
				if s, ok := item.(string); ok {
					if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "\\") || strings.HasPrefix(s, "@") {
						return errors.New("Xray local socket addresses are not allowed")
					}
				}
			}
			if strings.HasPrefix(canonical, "allowinsecure") || strings.HasPrefix(canonical, "skipcertverify") {
				if item != false {
					return errors.New("Xray TLS certificate verification bypass is not allowed")
				}
			}
			for _, word := range []string{"file", "script", "lua", "command", "exec", "plugin", "browser", "listen", "controller", "management", "socket", "sockopt", "tun", "process", "api", "environment", "finalmask", "geodata", "certificatepath", "keypath", "download", "env", "external", "uds", "unix", "reverse", "fallback", "bind", "interface", "geofile"} {
				// Keys of native DNS host maps may contain these words. Fail closed
				// rather than assume their meaning for unverified field contexts.
				if strings.Contains(canonical, word) {
					return errors.New("Xray configuration contains an unsupported security-sensitive field")
				}
			}
			if err := rejectUnsafe(item); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range v {
			if err := rejectUnsafe(item); err != nil {
				return err
			}
		}
	case string:
		lower := strings.ToLower(strings.TrimSpace(v))
		for _, prefix := range []string{"file:", "unix:", "http+unix:", "ext:", "exec:", "lua:"} {
			if strings.HasPrefix(lower, prefix) {
				return errors.New("Xray external file/socket/script references are not allowed")
			}
		}
	}
	return nil
}

func safeLog(v any) (map[string]any, error) {
	log := map[string]any{"access": "none", "error": "none", "loglevel": "warning"}
	if v == nil {
		return log, nil
	}
	o, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("invalid Xray log configuration")
	}
	for k, value := range o {
		switch k {
		case "access", "error":
			if value != "none" {
				return nil, errors.New("Xray writing logs to paths or streams is disabled")
			}
		case "loglevel":
			switch value {
			case "none", "error", "warning":
				log[k] = value
			default:
				return nil, errors.New("Xray verbose or unknown log level is disabled")
			}
		case "dnsLog":
			if value != false {
				return nil, errors.New("Xray DNS logging is disabled")
			}
			log[k] = value
		default:
			return nil, errors.New("unsupported Xray log field")
		}
	}
	return log, nil
}

// Parse one JSON value, retaining exact numbers. Reject duplicate keys even
// when their spelling differs only by case (Go-based config readers may match
// case-insensitively), excessive nesting, and untrusted syntax error contents.
func readValue(dec *json.Decoder, depth int) (any, error) {
	if depth > 64 {
		return nil, errors.New("Xray config nesting exceeds 64 levels")
	}
	t, err := dec.Token()
	if err != nil {
		return nil, errors.New("invalid Xray JSON")
	}
	delim, ok := t.(json.Delim)
	if !ok {
		return t, nil
	}
	switch delim {
	case '{':
		obj := map[string]any{}
		seen := map[string]bool{}
		for dec.More() {
			key, e := dec.Token()
			k, ok := key.(string)
			if e != nil || !ok {
				return nil, errors.New("invalid Xray JSON object key")
			}
			fold := strings.ToLower(k)
			if seen[fold] {
				return nil, errors.New("duplicate Xray JSON object key")
			}
			seen[fold] = true
			v, e := readValue(dec, depth+1)
			if e != nil {
				return nil, e
			}
			obj[k] = v
		}
		if _, err := dec.Token(); err != nil {
			return nil, errors.New("invalid Xray JSON object")
		}
		return obj, nil
	case '[':
		a := []any{}
		for dec.More() {
			v, e := readValue(dec, depth+1)
			if e != nil {
				return nil, e
			}
			a = append(a, v)
		}
		if _, err := dec.Token(); err != nil {
			return nil, errors.New("invalid Xray JSON array")
		}
		return a, nil
	default:
		return nil, errors.New("invalid Xray JSON")
	}
}

// The supervisor supplies the generated local configPath and sets cmd.Dir to
// its private workDir. No confdir or URL-based inputs are used.
func RunArgs(configPath, workDir string) []string {
	return []string{"run", "-config=" + configPath, "-format=json"}
}
func CheckArgs(configPath, workDir string) []string {
	return append(RunArgs(configPath, workDir), "-test")
}
func VersionArgs() []string { return []string{"version"} }
