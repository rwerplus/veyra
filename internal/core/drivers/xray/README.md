# Xray native client driver (v1)

The editor accepts strict UTF-8 native JSON, not YAML, subscriptions, scripts,
or translated sing-box/Clash rules. It retains allowed native outbound,
routing, DNS, policy and FakeDNS objects. Validations are deliberately
conservative: unknown top-level and listener/outer-outbound fields reject the
entire file. Nested protocol fields are retained; the Xray executable's
`run -test` is required before launch and is necessary but not sufficient to
guarantee runtime interoperability.

- The only managed endpoint is TCP loopback `127.0.0.1:mixedPort`. The Xray
  `socks` inbound also handles HTTP (including CONNECT). UDP is disabled.
  Existing input may omit inbounds, supply an empty array or provide one
  local socks/mixed inbound. The original inbound tag and supported sniffing
  are retained; the runtime replaces its port with Velora's assigned port.
  More than one inbound, authentication, server inbounds, non-loopback
  addresses, custom transports, TUN and unsupported inbound settings reject
  the file. There is no automatic network-service conversion.
- Only explicitly allowed client outbound protocol families are supported:
  freedom/direct, blackhole/block, SOCKS, HTTP, VLESS, VMess, Trojan,
  Shadowsocks, DNS. Path-based certificates/geodata, UNIX sockets,
  transparent/raw socket controls, browser dialers, scripts, external
  configuration files and TLS verification bypasses are rejected.
  The conservative security checks may reject otherwise valid advanced
  configurations. Logs are disabled for access/error outputs to avoid
  writing user-chosen paths and exposing credentials; verbose/DNS logging
  isn't enabled.
- The Xray gRPC API, metrics and reverse features are not enabled or exposed.
  No runtime traffic stats, per-application connection records, group
  switching, Clash modes or controller capabilities are claimed.
- The external supervisor supplies and verifies a trusted executable, uses
  a private generated config file and working directory, and verifies real
  readiness with protocol probes. The driver's CLI arguments are
  `xray run -config=<private file> -format=json -test`,
  `xray run -config=<private file> -format=json`, and `xray version`.
  No `-confdir`, remote config arguments, shell or embedded binaries.
- The source-level HTTP/SOCKS behavior was checked against Xray v26.11.9;
  live binaries have not been exercised here. The supervisor must verify
  both HTTP CONNECT and SOCKS; an open TCP port alone is not proof of a
  functional proxy. Native Xray API/metrics are not authenticated by this
  driver, so they remain deliberately unavailable.

Primary upstream references:
- [Xray v26.11.9](https://github.com/XTLS/Xray-core/releases/tag/v26.11.9)
- [Xray SOCKS inbound](https://xtls.github.io/en/config/inbounds/socks.html)
- [v26.11.9 SOCKS server implementation](https://github.com/XTLS/Xray-core/blob/v26.11.9/proxy/socks/server.go)
- [Config structure](https://xtls.github.io/en/config/)
- [CLI parameters](https://github.com/XTLS/Xray-docs-next/blob/main/docs/en/document/command.md)
