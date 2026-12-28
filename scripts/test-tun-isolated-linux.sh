#!/usr/bin/env bash
# Real TUN integration gate; only GitHub-hosted disposable Linux runners.
# No ordinary local build or host network operation is permitted.
set -euo pipefail

if [[ "${GITHUB_ACTIONS:-}" != "true" || "${RUNNER_ENVIRONMENT:-}" != "github-hosted" || "$(uname -s)" != "Linux" ]]; then
  printf '%s\n' 'Refusing TUN integration outside a GitHub-hosted Linux runner.' >&2
  exit 2
fi
for cmd in sudo ip openssl tcpdump jq go grep timeout awk sysctl; do
  command -v "$cmd" >/dev/null || { echo "TUN acceptance unavailable: missing $cmd" >&2; exit 2; }
done
sudo -n true || { echo "TUN acceptance unavailable: CI sudo permission missing" >&2; exit 2; }
sudo -n test -c /dev/net/tun || { echo "TUN acceptance unavailable: /dev/net/tun is missing/not a character device" >&2; exit 2; }

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
WORK="$(mktemp -d "${RUNNER_TEMP:-/tmp}/tun-qa.XXXXXXXX")"
REPORT="${TUN_QA_REPORT_DIR:-$ROOT/qa-report/tun-linux}"
mkdir -p "$REPORT"
REPORT="$(cd "$REPORT" && pwd)"
: > "$REPORT/steps.txt"
CLIENT="tun-client-$$-$RANDOM"
FIXTURE="tun-fixture-$$-$RANDOM"
CLIENT_CREATED=0
FIXTURE_CREATED=0
SERVER_WRAPPER=""
CAPTURE_WRAPPER=""
SERVER_PID=""
CAPTURE_PID=""
CAPTURE_PIDFILE="$WORK/capture.pid"
CLEANUP_ERRORS=0
# All privileged commands below are restricted to this runner and the two
# namespaces created by this test; no host route, sysctl or proxy is modified.
note() { printf '%s\n' "$*" | tee -a "$REPORT/steps.txt"; }
namespace_pid() {
  local ns="$1" pid="$2"
  [[ "$pid" =~ ^[0-9]+$ ]] && sudo -n ip netns pids "$ns" 2>/dev/null | grep -Fxq "$pid"
}
stop_job() {
  local ns="$1" pid="$2" wrapper="$3" signal="$4"
  if namespace_pid "$ns" "$pid"; then
    sudo -n kill "-$signal" "$pid" 2>/dev/null || true
    # Bound cleanup. Only terminate the process again after confirming it still
    # belongs to our isolated namespace, never a PID recycled on the host.
    for _ in $(seq 1 30); do
      namespace_pid "$ns" "$pid" || break
      sleep 0.1
    done
    if namespace_pid "$ns" "$pid"; then
      sudo -n kill -KILL "$pid" 2>/dev/null || true
      CLEANUP_ERRORS=1
    fi
  fi
  if [[ -n "$wrapper" ]]; then
    for _ in $(seq 1 30); do
      kill -0 "$wrapper" 2>/dev/null || break
      sleep 0.1
    done
    # Do not block forever if sudo itself became unresponsive.
    if kill -0 "$wrapper" 2>/dev/null; then CLEANUP_ERRORS=1; else wait "$wrapper" 2>/dev/null || true; fi
  fi
}
cleanup() {
  local rc=$?
  trap - EXIT INT TERM
  set +e
  # Stop each known process before deleting its namespace. Names are unique and
  # any residual PIDs are enumerated only from our disposable namespaces.
  if [[ -z "$CAPTURE_PID" && -s "$CAPTURE_PIDFILE" ]]; then read -r CAPTURE_PID < "$CAPTURE_PIDFILE"; fi
  if [[ -z "$SERVER_PID" && -f "$WORK/server.pid" ]]; then read -r SERVER_PID < "$WORK/server.pid"; fi
  stop_job "$CLIENT" "$CAPTURE_PID" "$CAPTURE_WRAPPER" INT
  stop_job "$FIXTURE" "$SERVER_PID" "$SERVER_WRAPPER" TERM
  for f in fixture.log fixture-stats.json capture.log capture.pcap good.log bad-ca.log bad-node.log no-tun.log bootstrap.log bootstrap-capture.log bootstrap-capture.pcap lan-auth.log; do
    if [[ -f "$WORK/$f" ]]; then sudo -n cp "$WORK/$f" "$REPORT/$f" && sudo -n chown "$(id -u):$(id -g)" "$REPORT/$f" || CLEANUP_ERRORS=1; fi
  done
  for ns in "$CLIENT" "$FIXTURE"; do
    if { [[ "$ns" == "$CLIENT" && "$CLIENT_CREATED" == 1 ]] || [[ "$ns" == "$FIXTURE" && "$FIXTURE_CREATED" == 1 ]]; }; then
      local pids
      pids="$(sudo -n ip netns pids "$ns" 2>/dev/null)"
      if [[ -n "$pids" ]]; then
        while read -r pid; do
          namespace_pid "$ns" "$pid" && sudo -n kill -TERM "$pid" 2>/dev/null || true
        done <<< "$pids"
        sleep 0.2
        pids="$(sudo -n ip netns pids "$ns" 2>/dev/null)"
        if [[ -n "$pids" ]]; then
          while read -r pid; do
            namespace_pid "$ns" "$pid" && sudo -n kill -KILL "$pid" 2>/dev/null || true
          done <<< "$pids"
        fi
      fi
      sudo -n ip netns del "$ns" || CLEANUP_ERRORS=1
      if sudo -n ip netns list | awk '{print $1}' | grep -Fxq "$ns"; then CLEANUP_ERRORS=1; fi
    fi
  done
  # Never preserve private test CA keys, fixture binaries, or temporary source
  # artifacts in the GitHub report. WORK is mktemp-generated above.
  sudo -n rm -rf -- "$WORK" || CLEANUP_ERRORS=1
  if [[ "$CLEANUP_ERRORS" != 0 ]]; then
    printf '%s\n' 'TUN fixture cleanup not confirmed.' | tee -a "$REPORT/steps.txt" >&2
    [[ "$rc" != 0 ]] || rc=1
  else
    printf '%s\n' 'TUN fixture processes and namespaces removed.' | tee -a "$REPORT/steps.txt"
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

note 'Preparing isolated TUN test binaries (GitHub CI only).'
# Compile before entering the no-egress namespaces. Dependencies were prepared
# by the parent workflow; no downloads are possible while actual tests run.
tags="${BUILD_TAGS:-with_quic,with_utls,with_wireguard,with_gvisor}"
go build -trimpath -tags tun_integration -o "$WORK/fixture" ./internal/platform/tun/testfixture
go test -c -tags "$tags,tun_integration" -o "$WORK/tun-test" ./internal/platform/tun

note 'Creating unique disposable namespaces and one veth pair.'
sudo -n ip netns add "$CLIENT"
CLIENT_CREATED=1
sudo -n ip netns add "$FIXTURE"
FIXTURE_CREATED=1
# Create both endpoints directly in the isolated namespaces, not on the host.
sudo -n ip -n "$CLIENT" link add c0 type veth peer name s0 netns "$FIXTURE"
for ns in "$CLIENT" "$FIXTURE"; do
  sudo -n ip -n "$ns" link set lo up
  sudo -n ip netns exec "$ns" sysctl -q -w net.ipv4.ip_forward=0
  sudo -n ip netns exec "$ns" sysctl -q -w net.ipv6.conf.all.forwarding=0
  sudo -n ip netns exec "$ns" sysctl -q -w net.ipv6.conf.all.disable_ipv6=0
done
sudo -n ip -n "$CLIENT" link set c0 up
sudo -n ip -n "$FIXTURE" link set s0 up
sudo -n ip -n "$CLIENT" addr add 192.0.2.1/30 dev c0
sudo -n ip -n "$FIXTURE" addr add 192.0.2.2/30 dev s0
sudo -n ip -n "$CLIENT" -6 addr add 2001:db8:1::1/64 dev c0 nodad
sudo -n ip -n "$FIXTURE" -6 addr add 2001:db8:1::2/64 dev s0 nodad
# Only fixture service IPs are local in the fixture namespace. 192.0.2.12
# intentionally has no direct listener. 192.0.2.13 is the absent-proxy negative.
for ipaddr in 192.0.2.10 192.0.2.11 192.0.2.13; do
  sudo -n ip -n "$FIXTURE" addr add "$ipaddr/32" dev lo
done
sudo -n ip -n "$CLIENT" route add default via 192.0.2.2 dev c0
sudo -n ip -n "$CLIENT" -6 route add default via 2001:db8:1::2 dev c0
# No fixture gateway, forwarding or NAT. The client default is meaningful for
# sing-box's interface auto-detection, but leads only to the closed fixture.
if [[ -n "$(sudo -n ip -n "$FIXTURE" -4 route show default)" || -n "$(sudo -n ip -n "$FIXTURE" -6 route show default)" ]]; then
  echo 'Fixture unexpectedly has external gateway; refusing test.' >&2
  exit 1
fi
if ! sudo -n ip netns exec "$CLIENT" sh -c 'test -c /dev/net/tun && test "$(readlink /proc/self/ns/net)" != "$(readlink /proc/1/ns/net)"'; then
  echo 'TUN acceptance unavailable: namespace or TUN device preflight failed.' >&2
  exit 2
fi
# Check actual effective CAP_NET_ADMIN (not merely UID 0).
caphex="$(sudo -n ip netns exec "$CLIENT" sh -c "awk '/^CapEff:/{print \$2}' /proc/self/status")"
if [[ ! "$caphex" =~ ^[[:xdigit:]]{1,16}$ ]] || (( (16#$caphex & 0x1000) == 0 )); then
  echo 'TUN acceptance unavailable: CAP_NET_ADMIN not effective in fixture namespace.' >&2
  exit 2
fi
sudo -n ip -n "$CLIENT" -j addr show > "$REPORT/client-before-addresses.json"
sudo -n ip -n "$CLIENT" -j -4 route show table all > "$REPORT/client-before-v4.json"
sudo -n ip -n "$CLIENT" -j -6 route show table all > "$REPORT/client-before-v6.json"

note 'Creating ephemeral CA, signed DoH certificate and unrelated negative CA.'
openssl req -x509 -newkey rsa:2048 -nodes -sha256 -days 1 -subj '/CN=Isolated TUN QA root' \
  -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign' \
  -keyout "$WORK/ca.key" -out "$WORK/ca.pem" > /dev/null 2>&1
openssl req -newkey rsa:2048 -nodes -sha256 -subj '/CN=resolver.test' \
  -keyout "$WORK/doh.key" -out "$WORK/doh.csr" > /dev/null 2>&1
cat > "$WORK/doh.ext" <<'CERT'
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth
subjectAltName=DNS:resolver.test
CERT
openssl x509 -req -in "$WORK/doh.csr" -CA "$WORK/ca.pem" -CAkey "$WORK/ca.key" -CAcreateserial \
  -days 1 -sha256 -extfile "$WORK/doh.ext" -out "$WORK/doh.pem" > /dev/null 2>&1
openssl req -x509 -newkey rsa:2048 -nodes -sha256 -days 1 -subj '/CN=Wrong TUN QA root' \
  -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign' \
  -keyout "$WORK/wrong.key" -out "$WORK/wrong.pem" > /dev/null 2>&1

# PID file is the real namespace child, not the sudo wrapper; cleanup forwards
# SIGINT/TERM safely to exactly these processes.
sudo -n ip netns exec "$FIXTURE" sh -c 'echo $$ > "$1"; shift; exec "$@"' sh "$WORK/server.pid" \
  "$WORK/fixture" -cert "$WORK/doh.pem" -key "$WORK/doh.key" -report "$WORK/fixture-stats.json" -ready "$WORK/fixture.ready" \
  > "$WORK/fixture.log" 2>&1 &
SERVER_WRAPPER=$!
for _ in $(seq 1 80); do
  [[ -s "$WORK/fixture.ready" ]] && break
  kill -0 "$SERVER_WRAPPER" 2>/dev/null || { cat "$WORK/fixture.log"; exit 1; }
  sleep 0.1
done
[[ -s "$WORK/fixture.ready" && -s "$WORK/server.pid" ]] || { echo 'Controlled SOCKS/DoH did not become ready.'; exit 1; }
read -r SERVER_PID < "$WORK/server.pid"

note 'Negative baseline: plain TCP must not reach the synthetic marker without TUN.'
if sudo -n ip netns exec "$CLIENT" timeout 3 bash -c 'exec 3<>/dev/tcp/192.0.2.12/41081' > "$WORK/no-tun.log" 2>&1; then
  echo 'Synthetic marker was reachable directly; fixture isolation invalid.' >&2
  exit 1
fi
[[ "$(jq -er '.marker_replies' "$WORK/fixture-stats.json")" == 0 ]]

# A fresh unique PID file per capture avoids second-capture races. Read
# the actual namespace child only when both the packet writer and namespace
# process are confirmed; never trust a stale or empty PID file.
start_capture() {
  local prefix="$1" candidate=""
  CAPTURE_PIDFILE="$WORK/$prefix.pid"
  sudo -n ip netns exec "$CLIENT" sh -c 'echo $$ > "$1"; shift; exec "$@"' sh "$CAPTURE_PIDFILE" \
    env LC_ALL=C tcpdump -Z root --immediate-mode -n -i c0 -U -w "$WORK/$prefix.pcap" > "$WORK/$prefix.log" 2>&1 &
  CAPTURE_WRAPPER=$!
  for _ in $(seq 1 100); do
    if [[ -s "$CAPTURE_PIDFILE" ]] && read -r candidate < "$CAPTURE_PIDFILE" && namespace_pid "$CLIENT" "$candidate" && grep -q 'listening on' "$WORK/$prefix.log"; then
      CAPTURE_PID="$candidate"
      note "Capture $prefix ready."
      return 0
    fi
    if ! kill -0 "$CAPTURE_WRAPPER" 2>/dev/null; then break; fi
    sleep 0.1
  done
  if [[ -s "$CAPTURE_PIDFILE" ]]; then read -r CAPTURE_PID < "$CAPTURE_PIDFILE" || true; fi
  cat "$WORK/$prefix.log" >&2 || true
  echo "Capture $prefix not ready or namespace PID not confirmed." >&2
  return 1
}
start_capture capture

run_case() {
  local name="$1" ca="$2" proxy="$3" test_name="${4:-TestIsolatedTUNRealRouteAndDNS}"
  # env is whitelist-only, and the test binary is built before isolation.
  sudo -n ip netns exec "$CLIENT" env -i \
    PATH=/usr/sbin:/sbin:/usr/bin:/bin HOME="$WORK" LC_ALL=C TZ=UTC \
    RUN_ISOLATED_TUN_TEST=1 TUN_FIXTURE_PROXY_IP="$proxy" TUN_FIXTURE_DOH_IP=192.0.2.11 \
    TUN_FIXTURE_DOH_NAME=resolver.test TUN_FIXTURE_TARGET_IP=192.0.2.12 SSL_CERT_FILE="$ca" \
    "$WORK/tun-test" -test.run "^$test_name$" -test.v -test.timeout=75s 2>&1 | tee "$WORK/$name.log"
}
stats() { jq -er "$1" "$WORK/fixture-stats.json"; }
assert_clean() {
  if sudo -n ip -n "$CLIENT" link show velora-tun >/dev/null 2>&1; then
    echo 'TUN adapter remained after stop.' >&2
    exit 1
  fi
  local family rule routes
  for family in -4 -6; do
    rule="$(sudo -n ip -n "$CLIENT" "$family" rule show)"
    if grep -Eq '(^|[[:space:]])(1874[2-9]|187[5-7][0-9]):|lookup 28742([[:space:]]|$)' <<< "$rule"; then
      echo 'Owned Linux TUN policy rule remained after stop.' >&2
      exit 1
    fi
    if routes="$(sudo -n ip -n "$CLIENT" "$family" route show table 28742 2>&1)"; then
      [[ -z "$routes" ]] || { echo 'Owned Linux TUN route table remained after stop.' >&2; exit 1; }
    elif ! grep -Fq 'FIB table does not exist' <<< "$routes"; then
      echo 'Unable to verify TUN route table cleanup.' >&2
      exit 1
    fi
  done
  # Confirm both default gateways still point only to the fixture peer.
  sudo -n ip -n "$CLIENT" -4 route show default | grep -Fq 'via 192.0.2.2 dev c0'
  sudo -n ip -n "$CLIENT" -6 route show default | grep -Fq 'via 2001:db8:1::2 dev c0'
}

note 'Positive: real route, TCP payload, encrypted DNS, and clean stop.'
run_case good "$WORK/ca.pem" 192.0.2.10
grep -Eq '^--- PASS: TestIsolatedTUNRealRouteAndDNS ' "$WORK/good.log"
assert_clean
[[ "$(stats '.marker_replies')" == 1 ]]
[[ "$(stats '.doh_queries')" -ge 1 ]]
[[ "$(stats '.direct_doh')" == 0 ]]
good_queries="$(stats '.doh_queries')"
good_tunnels="$(stats '.doh_tunnels')"

note 'Negative: unrelated CA must reject encrypted DNS after successful TCP marker.'
if run_case bad-ca "$WORK/wrong.pem" 192.0.2.10; then
  echo 'Wrong CA unexpectedly accepted.' >&2
  exit 1
fi
grep -Fq 'TUN DNS hijack/DoH returned no verified answer' "$WORK/bad-ca.log"
if grep -Eq 'isolated route restoration:|close isolated runtime:|test timed out' "$WORK/bad-ca.log"; then
  echo 'Wrong CA negative had an unrelated lifecycle failure.' >&2
  exit 1
fi
assert_clean
[[ "$(stats '.marker_replies')" == 2 ]]
[[ "$(stats '.doh_tunnels')" -gt "$good_tunnels" ]]
[[ "$(stats '.doh_queries')" == "$good_queries" ]]
[[ "$(stats '.direct_doh')" == 0 ]]

note 'Negative: unavailable proxy must not silently use direct fallback.'
if run_case bad-node "$WORK/ca.pem" 192.0.2.13; then
  echo 'Unavailable proxy unexpectedly succeeded.' >&2
  exit 1
fi
grep -Eq 'TUN TCP did not traverse synthetic SOCKS outlet|(dial|write) tcp .*192\.0\.2\.12:41081:' "$WORK/bad-node.log"
if grep -Eq 'isolated route restoration:|close isolated runtime:|test timed out' "$WORK/bad-node.log"; then
  echo 'Unavailable proxy negative had an unrelated lifecycle failure.' >&2
  exit 1
fi
assert_clean
[[ "$(stats '.marker_replies')" == 2 ]]
[[ "$(stats '.doh_queries')" == "$good_queries" ]]

note 'Inspect physical veth capture for real proxy traffic and absence of bypass.'
# Immediate-mode capture avoids the libpcap buffering race on the fast negative connection; allow the writer to drain before SIGINT.
sleep 0.3
stop_job "$CLIENT" "$CAPTURE_PID" "$CAPTURE_WRAPPER" INT
rm -f -- "$CAPTURE_PIDFILE"
CAPTURE_PID=""
CAPTURE_WRAPPER=""
# Require tcpdump itself to have completed and retained all packets; inability
# to decode the capture is an acceptance failure, never a zero-packet pass.
if ! grep -Eq '^0 packets dropped by kernel$' "$WORK/capture.log"; then
  cat "$WORK/capture.log"
  echo 'Capture completeness not verified.' >&2
  exit 1
fi
sudo -n tcpdump -nn -r "$WORK/capture.pcap" 'host 192.0.2.10 and tcp port 41080' > "$REPORT/observed-proxy.txt"
[[ -s "$REPORT/observed-proxy.txt" ]] || { echo 'No actual proxy packets captured.' >&2; exit 1; }
sudo -n tcpdump -nn -r "$WORK/capture.pcap" 'host 192.0.2.13 and tcp port 41080' > "$REPORT/observed-unavailable-proxy.txt"
[[ -s "$REPORT/observed-unavailable-proxy.txt" ]] || { echo 'Unavailable node was never actually attempted.' >&2; exit 1; }
sudo -n tcpdump -nn -r "$WORK/capture.pcap" 'port 53 or (host 192.0.2.11 and tcp port 443)' > "$REPORT/dns-bypass.txt"
[[ ! -s "$REPORT/dns-bypass.txt" ]] || { echo 'Physical DNS bypass detected.' >&2; cat "$REPORT/dns-bypass.txt"; exit 1; }
[[ "$(stats '.direct_doh')" == 0 ]]
sudo -n tcpdump -nn -r "$WORK/capture.pcap" 'host 192.0.2.12 and tcp port 41081' > "$REPORT/marker-bypass.txt"
[[ ! -s "$REPORT/marker-bypass.txt" ]] || { echo 'Physical direct marker bypass detected.' >&2; cat "$REPORT/marker-bypass.txt"; exit 1; }
# A separate capture permits ONLY the explicitly configured encrypted
# bootstrap DNS query. The HTTPS fixture classifies and rejects every direct
# ordinary application query, proving that a domain-based node does not force
# unrelated DNS through the physical interface.
[[ "$(stats '.bootstrap_queries')" == 0 ]]
note 'Positive hostname node: encrypted direct bootstrap limited to proxy DNS, normal application DNS still proxied.'
start_capture bootstrap-capture
run_case bootstrap "$WORK/ca.pem" 192.0.2.10 TestIsolatedTUNHostnameBootstrap
grep -Eq '^--- PASS: TestIsolatedTUNHostnameBootstrap ' "$WORK/bootstrap.log"
assert_clean
[[ "$(stats '.marker_replies')" == 3 ]]
[[ "$(stats '.bootstrap_a')" -ge 1 ]]
[[ "$(stats '.bootstrap_queries')" -ge 1 ]]
[[ "$(stats '.doh_queries')" -gt "$good_queries" ]]
[[ "$(stats '.direct_doh')" == 0 ]]
sleep 0.3
stop_job "$CLIENT" "$CAPTURE_PID" "$CAPTURE_WRAPPER" INT
rm -f -- "$CAPTURE_PIDFILE"
CAPTURE_PID=""
CAPTURE_WRAPPER=""
grep -Eq '^0 packets dropped by kernel$' "$WORK/bootstrap-capture.log" || { echo 'Bootstrap capture completeness not verified.'; exit 1; }
sudo -n tcpdump -nn -r "$WORK/bootstrap-capture.pcap" 'host 192.0.2.11 and tcp port 443' > "$REPORT/observed-encrypted-bootstrap.txt"
[[ -s "$REPORT/observed-encrypted-bootstrap.txt" ]] || { echo 'Configured encrypted bootstrap was never actually reached.' >&2; exit 1; }
sudo -n tcpdump -nn -r "$WORK/bootstrap-capture.pcap" 'host 192.0.2.10 and tcp port 41080' > "$REPORT/observed-bootstrapped-proxy.txt"
[[ -s "$REPORT/observed-bootstrapped-proxy.txt" ]] || { echo 'Bootstrapped upstream was never actually reached.' >&2; exit 1; }
sudo -n tcpdump -nn -r "$WORK/bootstrap-capture.pcap" 'port 53 or (host 192.0.2.12 and tcp port 41081)' > "$REPORT/bootstrap-bypass.txt"
[[ ! -s "$REPORT/bootstrap-bypass.txt" ]] || { echo 'Plaintext DNS or direct marker bypass detected during bootstrap.' >&2; cat "$REPORT/bootstrap-bypass.txt"; exit 1; }
sudo -n ip -n "$CLIENT" -j addr show > "$REPORT/client-after-addresses.json"
sudo -n ip -n "$CLIENT" -j -4 route show table all > "$REPORT/client-after-v4.json"
sudo -n ip -n "$CLIENT" -j -6 route show table all > "$REPORT/client-after-v6.json"
note 'Authenticated LAN: real HTTP and SOCKS5 marker traffic; unauthenticated/wrong password and SOCKS4 rejected.'
# Additional private address belongs exclusively to the disposable test namespace.
# This is never a change to the GitHub runner host network.
sudo -n ip -n "$CLIENT" addr add 10.77.0.1/32 dev lo
before_lan_markers="$(stats '.marker_replies')"
run_case lan-auth "$WORK/ca.pem" 192.0.2.10 TestIsolatedAuthenticatedLAN
grep -Eq '^--- PASS: TestIsolatedAuthenticatedLAN ' "$WORK/lan-auth.log"
[[ "$(stats '.marker_replies')" -eq $((before_lan_markers+2)) ]]
sudo -n ip -n "$CLIENT" addr del 10.77.0.1/32 dev lo
assert_clean
note 'Compare all three TUN stacks against the same closed fixture and verify cleanup.'
run_case stacks "$WORK/ca.pem" 192.0.2.10 TestIsolatedTUNStackPerformance
grep -Eq '^--- PASS: TestIsolatedTUNStackPerformance ' "$WORK/stacks.log"
grep 'TUN_PERF ' "$WORK/stacks.log" > "$REPORT/stack-performance.txt"
[[ "$(wc -l < "$REPORT/stack-performance.txt")" -eq 3 ]]
assert_clean
note 'PASS: isolated Linux IP/hostname actual TCP/DNS TUN path, scoped encrypted bootstrap, untrusted CA and unavailable proxy rejected, no captured unauthorized DNS/marker bypass, sampled routes restored.'
