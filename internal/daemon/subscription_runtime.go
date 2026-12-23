package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"veyra/internal/api"
	"veyra/internal/parser"
	"veyra/internal/storage"
)

type subscriptionError struct {
	status int
	msg    string
}

func (e *subscriptionError) Error() string  { return e.msg }
func subError(status int, msg string) error { return &subscriptionError{status, msg} }
func (d *Daemon) handleUpdateSubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, 405, "method not allowed")
		return
	}
	id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if id <= 0 {
		writeError(w, 400, "缺少分组 ID")
		return
	}
	result, e := d.refreshSubscription(r.Context(), id)
	if e != nil {
		var se *subscriptionError
		if errors.As(e, &se) {
			writeError(w, se.status, se.msg)
		} else {
			writeError(w, 500, "订阅更新失败")
		}
		return
	}
	writeJSON(w, 200, result)
}

// Every explicit/automatic refresh shares this code path, including per-group
// concurrency protection. A failed fetch/parse never deletes old nodes.
func (d *Daemon) refreshSubscription(ctx context.Context, id int64) (result api.UpdateSubResp, err error) {
	d.subRefreshMu.Lock()
	if d.subInFlight == nil {
		d.subInFlight = map[int64]bool{}
		d.subAttempt = map[int64]time.Time{}
	}
	if d.subInFlight[id] {
		d.subRefreshMu.Unlock()
		return result, subError(409, "该订阅正在更新")
	}
	d.subInFlight[id] = true
	d.subAttempt[id] = time.Now()
	d.subRefreshMu.Unlock()
	defer func() {
		d.subRefreshMu.Lock()
		delete(d.subInFlight, id)
		d.subRefreshMu.Unlock()
		if err != nil {
			d.appendLog("warn", "sub", fmt.Sprintf("订阅分组 #%d：%s", id, err.Error()))
		}
	}()
	g, e := d.repo.GetGroup(ctx, id)
	if e != nil {
		return result, subError(404, "分组不存在")
	}
	subURL := strings.TrimSpace(g.SubURL)
	u, e := url.Parse(subURL)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return result, subError(400, "订阅地址必须是有效 HTTPS URL")
	}
	settings, e := d.repo.LoadSettings(ctx)
	if e != nil {
		return result, subError(500, "读取订阅请求设置失败")
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil // only explicit setting chooses via Veyra, never ambient env
	if g.SubUseProxy {
		port := settings.MixedPort
		if native := d.external.State(); native.Running {
			port = native.Port
		} else if !d.engine.Running() {
			return result, subError(409, "此订阅要求走代理，请先连接节点")
		}
		proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
		tr.Proxy = http.ProxyURL(proxy)
	}
	defer tr.CloseIdleConnections()
	httpClient := &http.Client{Transport: tr, Timeout: time.Duration(settings.SubscriptionTimeoutSec) * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.User != nil || len(via) >= 10 {
			return errors.New("不安全或过多的订阅重定向")
		}
		return nil
	}}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, subURL, nil)
	if e != nil {
		return result, subError(400, "订阅地址无效")
	}
	req.Header.Set("User-Agent", settings.SubscriptionUserAgent)
	resp, e := httpClient.Do(req)
	if e != nil {
		return result, subError(502, "订阅拉取失败，请检查网络、代理和地址（凭据已隐藏）")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return result, subError(502, fmt.Sprintf("订阅服务器返回 HTTP %d", resp.StatusCode))
	}
	body, e := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if e != nil {
		return result, subError(502, "读取订阅内容失败")
	}
	if len(body) > 4<<20 {
		return result, subError(422, "订阅内容过大，旧节点保留")
	}
	parsed, errs := parser.ParseBatch(string(body))
	parsed, errs = validateImportedProfiles(parsed, errs)
	var errMsgs []string
	for _, itemErr := range errs {
		errMsgs = append(errMsgs, itemErr.Error())
	}
	if len(parsed) == 0 {
		msg := "订阅没有可用节点，旧配置未变更"
		if len(errMsgs) > 0 {
			msg = fmt.Sprintf("订阅无可用节点（共 %d 条错误），旧配置未变更：%s", len(errMsgs), errMsgs[0])
		}
		return result, subError(422, msg)
	}
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	current, e := d.repo.GetGroup(ctx, id)
	if e != nil || strings.TrimSpace(current.SubURL) != subURL || current.SubUseProxy != g.SubUseProxy {
		return result, subError(409, "订阅请求设置已变化，请重新更新")
	}
	if info := strings.TrimSpace(resp.Header.Get("subscription-userinfo")); info != "" {
		current.SubUserinfoRaw = info
	}
	protected, e := d.protectedProfileIDs(ctx)
	if e != nil {
		return result, subError(500, "检查节点引用失败")
	}
	imported, e := d.repo.RefreshSubscription(ctx, *current, parsed, protected)
	if e != nil {
		return result, subError(409, "订阅无法原子替换：可能有节点被运行核心或策略组引用，旧配置保留")
	}
	current, e = d.repo.GetGroup(ctx, id)
	if e != nil {
		return result, subError(500, "订阅保存后读取分组失败")
	}
	d.reconcileActiveProfileSetting(ctx)
	if len(errMsgs) > 0 {
		d.appendLog("warn", "sub", fmt.Sprintf("订阅分组 #%d 同步 %d 个节点，跳过 %d 项：%s", id, imported, len(errMsgs), errMsgs[0]))
	} else {
		d.appendLog("info", "sub", fmt.Sprintf("订阅分组 #%d 同步 %d 个节点", id, imported))
	}
	d.broadcast(api.DaemonEvent{Type: "profiles_changed"}, nil)
	return api.UpdateSubResp{Group: *current, Imported: imported, Errors: errMsgs}, nil
}

func subscriptionDue(g storage.Group, now, lastAttempt time.Time) bool {
	if g.SubAutoUpdateMin <= 0 || strings.TrimSpace(g.SubURL) == "" {
		return false
	}
	// No retry storms after startup or provider failure; attempt again after
	// the configured interval, with a minimum one-minute guard.
	interval := time.Duration(g.SubAutoUpdateMin) * time.Minute
	last := time.Unix(g.SubLastUpdatedAt, 0)
	if lastAttempt.After(last) {
		last = lastAttempt
	}
	return now.Sub(last) >= interval
}
func (d *Daemon) subscriptionLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			groups, e := d.repo.ListGroups(ctx)
			if e != nil {
				continue
			}
			// Sequential background work leaves the manual update path responsive;
			// each group's in-flight guard rejects overlap.
			for _, g := range groups {
				if ctx.Err() != nil {
					return
				}
				d.subRefreshMu.Lock()
				prior := d.subAttempt[g.ID]
				busy := d.subInFlight[g.ID]
				d.subRefreshMu.Unlock()
				if busy || !subscriptionDue(g, now, prior) {
					continue
				}
				c, cancel := context.WithTimeout(ctx, 65*time.Second)
				_, _ = d.refreshSubscription(c, g.ID)
				cancel()
			}
		}
	}
}
