# TUN independent acceptance (not ordinary UI/unit tests)

The default tests are configuration and transaction tests only. They must never
claim that a real interface, packet route, DNS or restoration passed.

## Linux controlled isolated test

Provision two throwaway Linux network namespaces (or a disposable VM and a
separate client namespace). Use veth, with no external uplink/NAT, permit only
controlled RFC 5737 endpoint traffic. Give the client namespace default IPv4 and
IPv6 routes through the fixture namespace so sing-box has a real physical
interface to auto-detect. Its network namespace must differ from PID 1. Bring up
loopback; ensure CAP_NET_ADMIN, character device /dev/net/tun and iproute2.
Do not run on the developer's current network.

Fixture namespace:
- SOCKS5 at 192.0.2.10:41080, unauthenticated test-only. Accept CONNECT to
  192.0.2.12:41081; only when exact payload `tun-probe` arrives return
  `tun-marker`. Reject arbitrary destinations. For 192.0.2.11:443, relay only to
  the controlled encrypted DNS service.
- HTTPS DNS at 192.0.2.11:443/dns-query with ephemeral test CA and TLS name
  resolver.test; return an A response for probe.test, 192.0.2.123. Install
  trust only inside the disposable test environment (e.g. SSL_CERT_FILE for
  Linux test process), never disable TLS verification. Expose no UDP/TCP 53.
- Plain 192.0.2.12:41081 must **not** listen on fixture host: the marker must
  come only through the SOCKS fixture.
- Capture packets on veth and compare fixture counters: no UDP/TCP 53 or
  direct HTTPS DNS packets may cross; HTTPS resolver must be reached only by
  SOCKS fixture. Deliberately test wrong CA, wrong node, node launch failure,
  cancellation/rollback, and require failed probes to fail the job. For
  hostname-node test, use the same controlled HTTPS bootstrap fixture, assert
  that only node hostname lookups reach direct encrypted bootstrap and no
  ordinary application lookup leaks to it.

Run the real optional test from the client namespace as an explicitly
authorized process, e.g.:
```sh
RUN_ISOLATED_TUN_TEST=1 \
TUN_FIXTURE_PROXY_IP=192.0.2.10 \
TUN_FIXTURE_DOH_IP=192.0.2.11 \
TUN_FIXTURE_DOH_NAME=resolver.test \
TUN_FIXTURE_TARGET_IP=192.0.2.12 \
SSL_CERT_FILE=/fixture/test-ca.pem \
go test -tags with_gvisor,tun_integration -run '^TestIsolatedTUNRealRouteAndDNS$' ./internal/platform/tun
```

The integration source checks the isolated namespace guard, actual embedded
core startup, configured dual stack interface, four OS route lookups, real
unproxied TCP socket marker through SOCKS, UDP DNS interception and a verified
DoH A response, and teardown routes. It is not run by the default CI.
Packet capture and hostname/bootstrap fixture remain additional acceptance
gates; no external test endpoint or user subscription is allowed.

## Windows (priority) and macOS

Use clean throwaway snapshots/VMs, not developer or customer machines.
Windows: a direct daemon request from a normal user must deny without UAC.
In the desktop, check that cancelling the restart dialog and declining UAC
both leave the original connection and proxy untouched. A confirmed restart
must wait for the old daemon to exit, then verify the new daemon's privilege.
Check preselection without connecting, reconnecting the active node and
connecting a different selected node. Verify the pinned signed Wintun
dependency can create a real adapter, inspect effective IPv4/IPv6 routes and
DNS settings, record WFP/filter state before and after. No automatic privilege
escalation or elevation of an untrusted process. Use controlled local TCP,
UDP, DNS and IPv6 fixtures; capture physical interface traffic to verify the
Windows multihomed resolver does not leak plaintext queries. Toggle, reload
node/mode/rules while active, stop, launch failure, terminate process/crash and
network change tests. Validate exit removes owned adapter addresses, routes
and WFP session, and restores previous system proxy.

macOS: normal-user deny first; only an explicitly authorized isolated elevated
process may use utun and routes. Inspect baseline IPv4/IPv6 routes and system
DNS service state, test payload and encrypted DNS as above. Native strict_route
does not document a macOS system firewall or universal DNS guarantee; separately
validate all physical DNS paths and failure behavior. A route readback alone
does not prove universal DNS leak protection.

On all platforms, if a previously active third-party VPN changes route/DNS
while testing, report restoration as unverified. Never delete unknown routes,
firewall rules or interfaces. Crash-safe fail-closed network protection is
a separate system kill-switch capability, not provided by TUN itself.
