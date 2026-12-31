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
	"sync"
	"time"

	"veyra/internal/storage"
)

type Client struct {
	address    string
	tokenMu    sync.RWMutex
	token      string
	release    func() error
	attach     func() error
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
			Timeout:   25 * time.Second,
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
	req, err := http.NewRequestWithContext(ctx, method, "http://veyra.ipc"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.credential())
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := c.httpClient
	if req.URL.Path == "/v1/backup/create" || req.URL.Path == "/v1/backup/preview" || req.URL.Path == "/v1/backup/restore" || req.URL.Path == "/v1/groups/update" || path == "/v1/profiles/ping" || path == "/v1/proxy/mode" || path == "/v1/core/stop" || path == "/v1/core/start" || path == "/v1/core/check" || path == "/v1/policy" || path == "/v1/policy/connection" || path == "/v1/cores/install" || path == "/v1/cores/start" || path == "/v1/cores/config" || path == "/v1/cores/rules" {
		// Only these explicit, cancellable user operations may wait for a
		// package download or candidate validation/rollback.
		copyClient := *client
		copyClient.Timeout = 5 * time.Minute
		client = &copyClient
	}
	resp, err := client.Do(req)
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

func (c *Client) CheckConnection(ctx context.Context) (*RuntimeStatus, error) {
	var out RuntimeStatus
	if err := c.doJSON(ctx, http.MethodPost, "/v1/core/check", nil, &out); err != nil {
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

func (c *Client) SaveGroup(ctx context.Context, g storage.Group) (*storage.Group, error) {
	var out storage.Group
	if err := c.doJSON(ctx, http.MethodPost, "/v1/groups", g, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteGroup(ctx context.Context, id int64) error {
	return c.doJSON(ctx, http.MethodDelete, "/v1/groups?id="+strconv.FormatInt(id, 10), nil, nil)
}

func (c *Client) UpdateSubscription(ctx context.Context, groupID int64) (*UpdateSubResp, error) {
	var out UpdateSubResp
	if err := c.doJSON(ctx, http.MethodPost, "/v1/groups/update?id="+strconv.FormatInt(groupID, 10), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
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

func (c *Client) PingProfiles(ctx context.Context, req PingReq) ([]PingResult, error) {
	var out []PingResult
	if err := c.doJSON(ctx, http.MethodPost, "/v1/profiles/ping", req, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) ListRoutingProfiles(ctx context.Context) ([]storage.RoutingProfile, error) {
	var out []storage.RoutingProfile
	if err := c.doJSON(ctx, http.MethodGet, "/v1/routing", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) ListRoutingRules(ctx context.Context, routingProfileID int64) ([]storage.RoutingRule, error) {
	var out []storage.RoutingRule
	path := "/v1/routing/rules?routing_profile_id=" + strconv.FormatInt(routingProfileID, 10)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) SaveRoutingRule(ctx context.Context, rule storage.RoutingRule) (*storage.RoutingRule, error) {
	var out storage.RoutingRule
	if err := c.doJSON(ctx, http.MethodPost, "/v1/routing/rules", rule, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteRoutingRule(ctx context.Context, id int64) error {
	return c.doJSON(ctx, http.MethodDelete, "/v1/routing/rules?id="+strconv.FormatInt(id, 10), nil, nil)
}

func (c *Client) SetFavorite(ctx context.Context, id int64, favorite bool) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/profiles/favorite", map[string]any{"id": id, "favorite": favorite}, nil)
}

func (c *Client) UpdateRuleSets(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/routing/sets", nil, nil)
}

func (c *Client) SearchRuleSet(ctx context.Context, tag, query string, offset int) (*RuleSetPage, error) {
	var out RuleSetPage
	values := url.Values{"tag": {tag}, "query": {query}, "offset": {strconv.Itoa(offset)}}
	if err := c.doJSON(ctx, http.MethodGet, "/v1/routing/sets?"+values.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) TestRule(ctx context.Context, req TestRuleReq) (*TestRuleResp, error) {
	var out TestRuleResp
	if err := c.doJSON(ctx, http.MethodPost, "/v1/routing/test", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PreviewRoutingJSON(ctx context.Context, req PreviewRoutingReq) (string, error) {
	var out PreviewRoutingResp
	if err := c.doJSON(ctx, http.MethodPost, "/v1/routing/preview", req, &out); err != nil {
		return "", err
	}
	return out.JSON, nil
}

func (c *Client) ListConnections(ctx context.Context) ([]ActiveConnection, error) {
	var out []ActiveConnection
	if err := c.doJSON(ctx, http.MethodGet, "/v1/connections", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) CloseConnection(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, "/v1/connections?id="+url.QueryEscape(id), nil, nil)
}

func (c *Client) ScanWARP(ctx context.Context) ([]WARPEndpointResult, error) {
	var out []WARPEndpointResult
	if err := c.doJSON(ctx, http.MethodPost, "/v1/tools/warp", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) CheckServices(ctx context.Context) ([]ServiceCheckResult, error) {
	var out []ServiceCheckResult
	if err := c.doJSON(ctx, http.MethodPost, "/v1/tools/check", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://veyra.ipc/v1/events?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.credential())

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

func (c *Client) GetPolicy(ctx context.Context) (storage.PolicyDocument, error) {
	var p storage.PolicyDocument
	err := c.doJSON(ctx, http.MethodGet, "/v1/policy", nil, &p)
	return p, err
}

func (c *Client) AssignConnectionRule(ctx context.Context, req NativeRuleRequest) (storage.PolicyDocument, error) {
	var p storage.PolicyDocument
	err := c.doJSON(ctx, http.MethodPost, "/v1/policy/connection", req, &p)
	return p, err
}

func (c *Client) SavePolicy(ctx context.Context, next storage.PolicyDocument) (storage.PolicyDocument, error) {
	var p storage.PolicyDocument
	err := c.doJSON(ctx, http.MethodPost, "/v1/policy", next, &p)
	return p, err
}

func (c *Client) ManagedCoreCatalog(ctx context.Context) (ManagedCoreCatalog, error) {
	var out ManagedCoreCatalog
	err := c.doJSON(ctx, http.MethodGet, "/v1/cores", nil, &out)
	return out, err
}
func (c *Client) CheckCoreRelease(ctx context.Context, kind string) (ManagedCoreRelease, error) {
	var out ManagedCoreRelease
	err := c.doJSON(ctx, http.MethodGet, "/v1/cores/check?kind="+url.QueryEscape(kind), nil, &out)
	return out, err
}
func (c *Client) InstallCore(ctx context.Context, req ManagedCoreRequest) (ManagedCoreVersion, error) {
	var out ManagedCoreVersion
	err := c.doJSON(ctx, http.MethodPost, "/v1/cores/install", req, &out)
	return out, err
}
func (c *Client) NativeCoreConfig(ctx context.Context, kind string) (ManagedCoreConfig, error) {
	var out ManagedCoreConfig
	err := c.doJSON(ctx, http.MethodGet, "/v1/cores/config?kind="+url.QueryEscape(kind), nil, &out)
	return out, err
}
func (c *Client) SaveNativeCoreConfig(ctx context.Context, req ManagedCoreRequest) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/cores/config", req, nil)
}
func (c *Client) StartNativeCore(ctx context.Context, req ManagedCoreRequest) (*RuntimeStatus, error) {
	var out RuntimeStatus
	err := c.doJSON(ctx, http.MethodPost, "/v1/cores/start", req, &out)
	return &out, err
}
func (c *Client) SetNativeCoreMode(ctx context.Context, mode string) (*RuntimeStatus, error) {
	var out RuntimeStatus
	err := c.doJSON(ctx, http.MethodPost, "/v1/cores/mode", map[string]string{"mode": mode}, &out)
	return &out, err
}

func (c *Client) NativeRuleTargets(ctx context.Context) (NativeRuleTargets, error) {
	var out NativeRuleTargets
	err := c.doJSON(ctx, http.MethodGet, "/v1/cores/rules", nil, &out)
	return out, err
}
func (c *Client) AssignNativeRule(ctx context.Context, req NativeRuleRequest) (*RuntimeStatus, error) {
	var out RuntimeStatus
	err := c.doJSON(ctx, http.MethodPost, "/v1/cores/rules", req, &out)
	return &out, err
}

func (c *Client) ReorderRoutingRules(ctx context.Context, id int64, ids []int64) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/routing/order", map[string]any{"Profile": id, "IDs": ids}, nil)
}

func (c *Client) credential() string { c.tokenMu.RLock(); defer c.tokenMu.RUnlock(); return c.token }
func (c *Client) CheckBuild(ctx context.Context, version string) error {
	st, err := c.GetStatus(ctx)
	if err != nil {
		return err
	}
	return st.CheckBuild(version)
}
func (s *RuntimeStatus) CheckBuild(version string) error {
	if s.AppBuild == version {
		return nil
	}
	v := s.AppBuild
	if v == "" {
		v = "旧版"
	}
	return fmt.Errorf("客户端 %s 与后台 %s 不一致，请先从托盘退出旧版 Velora 再打开新版", version, v)
}

// Configured once by the desktop that owns the child process. Neither callback
// nor credentials are exported to the WebView.
func (c *Client) SetTUNHandoff(release, attach func() error) { c.release = release; c.attach = attach }
func (c *Client) ReleaseForTUN() error {
	if c.release == nil {
		return fmt.Errorf("当前窗口没有后台控制权")
	}
	return c.release()
}
func (c *Client) AttachForTUN() error {
	if c.attach == nil {
		return fmt.Errorf("后台未就绪")
	}
	return c.attach()
}
func (c *Client) Adopt(next *Client) {
	c.Close()
	c.tokenMu.Lock()
	c.token = next.credential()
	c.tokenMu.Unlock()
}
