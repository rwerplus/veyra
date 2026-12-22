package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"vthrone/internal/storage"
)

type Client struct {
	address    string
	token      string
	httpClient *http.Client
	streamHTTP *http.Client
}

func NewClient(address, token string) *Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return DialContext(ctx, address)
	}
	transport := &http.Transport{
		DialContext: dial,
	}
	return &Client{
		address: address,
		token:   token,
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   15 * time.Second,
		},
		streamHTTP: &http.Client{
			Transport: transport,
		},
	}
}

func (c *Client) Close() {
	if c == nil {
		return
	}
	if tr, ok := c.httpClient.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, respBody any) error {
	var body io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://vthrone.ipc"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		var errEnv ErrorResp
		_ = json.NewDecoder(resp.Body).Decode(&errEnv)
		if errEnv.Error != "" {
			return fmt.Errorf("ipc %s %s (%d): %s", method, path, resp.StatusCode, errEnv.Error)
		}
		return fmt.Errorf("ipc %s %s: status %d", method, path, resp.StatusCode)
	}
	if respBody != nil {
		if err := json.NewDecoder(resp.Body).Decode(respBody); err != nil {
			return fmt.Errorf("decode %s response: %w", path, err)
		}
	}
	return nil
}

func (c *Client) GetStatus(ctx context.Context) (*RuntimeStatus, error) {
	var out RuntimeStatus
	if err := c.doJSON(ctx, http.MethodGet, "/v1/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) StartProfile(ctx context.Context, req StartProfileReq) (*RuntimeStatus, error) {
	var out RuntimeStatus
	if err := c.doJSON(ctx, http.MethodPost, "/v1/core/start", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) StopCore(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/core/stop", nil, nil)
}

func (c *Client) SetProxyMode(ctx context.Context, req ProxyModeReq) (*RuntimeStatus, error) {
	var out RuntimeStatus
	if err := c.doJSON(ctx, http.MethodPost, "/v1/proxy/mode", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListGroups(ctx context.Context) ([]storage.Group, error) {
	var out []storage.Group
	if err := c.doJSON(ctx, http.MethodGet, "/v1/groups", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) ListProfiles(ctx context.Context, groupID int64) ([]storage.Profile, error) {
	path := "/v1/profiles"
	if groupID > 0 {
		path += "?group_id=" + strconv.FormatInt(groupID, 10)
	}
	var out []storage.Profile
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) SaveProfile(ctx context.Context, p storage.Profile) (*storage.Profile, error) {
	var out storage.Profile
	if err := c.doJSON(ctx, http.MethodPost, "/v1/profiles/save", p, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteProfile(ctx context.Context, id int64) error {
	return c.doJSON(ctx, http.MethodDelete, "/v1/profiles?id="+strconv.FormatInt(id, 10), nil, nil)
}

func (c *Client) ImportContent(ctx context.Context, req ImportReq) (*ImportResult, error) {
	var out ImportResult
	if err := c.doJSON(ctx, http.MethodPost, "/v1/profiles/import", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListRoutingProfiles(ctx context.Context) ([]storage.RoutingProfile, error) {
	var out []storage.RoutingProfile
	if err := c.doJSON(ctx, http.MethodGet, "/v1/routing", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) PreviewRoutingJSON(ctx context.Context, req PreviewRoutingReq) (string, error) {
	var out PreviewRoutingResp
	if err := c.doJSON(ctx, http.MethodPost, "/v1/routing/preview", req, &out); err != nil {
		return "", err
	}
	return out.JSON, nil
}

func (c *Client) GetSettings(ctx context.Context) (storage.GlobalSettings, error) {
	var out storage.GlobalSettings
	err := c.doJSON(ctx, http.MethodGet, "/v1/settings", nil, &out)
	return out, err
}

func (c *Client) UpdateSettings(ctx context.Context, s storage.GlobalSettings) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/settings", s, nil)
}

func (c *Client) GetRecentLogs(ctx context.Context) ([]LogEntry, error) {
	var out []LogEntry
	if err := c.doJSON(ctx, http.MethodGet, "/v1/logs", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) SubscribeEvents(ctx context.Context, sub EventSubReq) (<-chan DaemonEvent, error) {
	q := url.Values{}
	if sub.IncludeTrafficStats {
		q.Set("traffic", "1")
	}
	if sub.IncludeConnections {
		q.Set("conns", "1")
	}
	if sub.IncludeLogs {
		q.Set("logs", "1")
	}
	if sub.StatsIntervalMs > 0 {
		q.Set("interval_ms", strconv.Itoa(sub.StatsIntervalMs))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://vthrone.ipc/v1/events?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.streamHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		resp.Body.Close()
		return nil, fmt.Errorf("subscribe events: status %d", resp.StatusCode)
	}

	ch := make(chan DaemonEvent, 64)
	go func() {
		defer resp.Body.Close()
		defer close(ch)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := bytes.TrimSpace(scanner.Bytes())
			if len(line) == 0 {
				continue
			}
			var ev DaemonEvent
			if err := json.Unmarshal(line, &ev); err != nil {
				continue
			}
			select {
			case ch <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}
