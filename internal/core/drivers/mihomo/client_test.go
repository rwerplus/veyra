package mihomo

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
)

const fixtureID = "82c383fd-2126-4879-be63-460e8d3c7e12"

// The fixture speaks the actual HTTP REST shapes, not a fake engine abstraction.
func TestControlReadsNativeConnectionAndMode(t *testing.T) {
	mode := "rule"
	active := true
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+fixtureSecret {
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/version":
			fmt.Fprint(w, `{"meta":true,"version":"1.19.35"}`)
		case r.Method == "GET" && r.URL.Path == "/connections":
			if active {
				fmt.Fprintf(w, `{"uploadTotal":42,"downloadTotal":73,"connections":[{"id":%q,"metadata":{"network":"tcp","type":"HTTP","inboundName":"mixed","destinationIP":"192.0.2.1","destinationPort":"443","host":"api.example.test","processPath":"/opt/browser","process":"browser"},"upload":11,"download":17,"start":"2026-01-01T00:00:00Z","chains":["leaf","group"],"rule":"Domain","rulePayload":"api.example.test"}]}`, fixtureID)
			} else {
				fmt.Fprint(w, `{"uploadTotal":42,"downloadTotal":73,"connections":[]}`)
			}
		case r.Method == "DELETE" && r.URL.Path == "/connections/"+fixtureID:
			active = false
			w.WriteHeader(204)
		case r.Method == "GET" && r.URL.Path == "/configs":
			fmt.Fprintf(w, `{"mode":%q}`, mode)
		case r.Method == "PATCH" && r.URL.Path == "/configs":
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !validMode(req["mode"]) {
				w.WriteHeader(400)
				return
			}
			mode = req["mode"]
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	p := server.Listener.Addr().(*net.TCPAddr).Port
	c := NewClient(p, fixtureSecret)
	ctx := context.Background()
	if err := c.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	up, down, activeCount, err := c.Stats(ctx)
	if err != nil || up != 42 || down != 73 || activeCount != 1 {
		t.Fatalf("wrong stats: %d %d %d %v", up, down, activeCount, err)
	}
	rows, err := c.Connections(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("connections: %v %v", rows, err)
	}
	r := rows[0]
	if r.ID != fixtureID || r.Domain != "api.example.test" || r.DestinationIP != "192.0.2.1" || r.Host != "api.example.test:443" || r.ProcessPath != "/opt/browser" || r.ProcessName != "browser" || r.Outbound != "group → leaf" || r.UploadBytes != 11 || r.DownloadBytes != 17 || r.Network != "TCP" {
		t.Fatalf("bad mapping: %+v", r)
	}
	if err = c.Mode(ctx, "global"); err != nil {
		t.Fatal(err)
	}
	if m, err := c.CurrentMode(ctx); err != nil || m != "global" {
		t.Fatalf("mode not applied: %s %v", m, err)
	}
	if err = c.CloseConnection(ctx, fixtureID); err != nil {
		t.Fatal(err)
	}
	if _, _, n, err := c.Stats(ctx); err != nil || n != 0 {
		t.Fatalf("closure not reflected: %d %v", n, err)
	}
	if err = NewClient(p, "wrong").Ready(ctx); err == nil {
		t.Fatal("unauthenticated client accepted")
	}
}
func TestControlRejectsMissingStatsAndUnconfirmedMode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/connections":
			fmt.Fprint(w, `{"uploadTotal":0,"downloadTotal":0}`)
		case "/configs":
			if r.Method == "PATCH" {
				w.WriteHeader(204)
			} else {
				fmt.Fprint(w, `{"mode":"rule"}`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := NewClient(server.Listener.Addr().(*net.TCPAddr).Port, fixtureSecret)
	if _, _, _, err := c.Stats(context.Background()); err == nil {
		t.Fatal("missing connections reported as zero")
	}
	if err := c.Mode(context.Background(), "global"); err == nil {
		t.Fatal("unconfirmed mode reported successful")
	}
	if err := c.CloseConnection(context.Background(), "../configs"); err == nil {
		t.Fatal("invalid id accepted")
	}
}
func TestControlNeverFollowsRedirect(t *testing.T) {
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirected control request")
		w.WriteHeader(200)
	}))
	defer sink.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, sink.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	_, portStr, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	p, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	if err = NewClient(p, fixtureSecret).Ready(context.Background()); err == nil {
		t.Fatal("redirect accepted")
	}
}
