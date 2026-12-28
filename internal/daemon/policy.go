package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"veyra/internal/api"
	"veyra/internal/core/builder"
	"veyra/internal/core/drivers/xray"
	"veyra/internal/platform/sysproxy"
	"veyra/internal/storage"
)

// buildPolicyConfig compiles a specific policy document against the effective
// daemon inventory. It also validates the actual sing-box option registry.
func (d *Daemon) buildPolicyConfig(ctx context.Context, profile *storage.Profile, rp *storage.RoutingProfile, settings storage.GlobalSettings, policy storage.PolicyDocument, profiles []storage.Profile) ([]byte, error) {
	var rules []storage.RoutingRule
	if rp != nil {
		var err error
		rules, err = d.repo.ListRoutingRules(ctx, rp.ID)
		if err != nil {
			return nil, err
		}
	}
	raw, err := buildWithTransport(builder.BuildInput{Profile: profile, RoutingProfile: rp, RoutingRules: rules, RuleSets: d.lists.active.Load(), Settings: settings, Policy: policy, PolicyProfiles: profiles}, d.profileXray)
	if err != nil {
		return nil, err
	}
	if _, err = builder.ParseAndValidate(ctx, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (d *Daemon) handlePolicy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	old, err := d.repo.LoadPolicy(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, old)
	case http.MethodPost:
		var next storage.PolicyDocument
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if r.URL.Path == "/v1/policy/connection" {
			var req api.NativeRuleRequest
			if err := dec.Decode(&req); err != nil {
				writeError(w, 400, "无效的连接分流请求")
				return
			}
			next, err = d.connectionPolicy(old, req)
			if err != nil {
				writeError(w, 409, err.Error())
				return
			}
		} else if err := dec.Decode(&next); err != nil {
			writeError(w, http.StatusBadRequest, "无效的覆写配置")
			return
		}
		var trailing any
		if err := dec.Decode(&trailing); err != io.EOF {
			writeError(w, http.StatusBadRequest, "仅允许一个 JSON 文档")
			return
		}
		if next.Revision != old.Revision {
			writeError(w, http.StatusConflict, "覆写已被其他操作更新，请重新打开后编辑")
			return
		}
		profiles, err := d.repo.ListProfiles(ctx, 0)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		next, err = builder.ValidatePolicy(next, profiles)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		settings, err := d.repo.LoadSettings(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.mu.RLock()
		active, activeRoute := d.activeProfile, d.activeRouting
		d.mu.RUnlock()
		running := d.engine.Running()
		profiles, finishMembers, err := d.stageMembers(ctx, settings, next, profiles, running && !directRouting(activeRoute))
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		defer finishMembers(false)
		// Validate the rule-mode configuration even if the current mode is direct.
		// A dormant invalid policy must not be stored then fail at the next mode switch.
		if active == nil && len(profiles) > 0 {
			p := profiles[0]
			active = &p
		}
		if active != nil {
			ruleProfile := &storage.RoutingProfile{Name: "规则校验", FinalOutbound: "proxy"}
			// When disconnected, the first inventory item may need Xray. Compile
			// the same loopback shape as a running relay, without launching it.
			validationProfile := active
			if !running && xray.UsesRelay(*active, settings.XrayInterface) {
				validationProfile = &storage.Profile{Protocol: "socks", Address: "127.0.0.1", Port: 1, ConfigJSON: "{}"}
			}
			raw, err := buildWithTransport(builder.BuildInput{Profile: validationProfile, RoutingProfile: ruleProfile, Settings: settings, Policy: next, PolicyProfiles: profiles}, d.profileXray)
			if err == nil {
				_, err = builder.ParseAndValidate(ctx, raw)
			}
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		var previousRaw []byte
		var previousProxy sysproxy.Config
		var tunRollback func() error
		hadTUN := d.tunSession != nil
		applyNow := running && active != nil && (activeRoute == nil || !activeRoute.IsPreset || activeRoute.Name != "直连模式")
		rollback := func() error {
			var restoreErr error
			if tunRollback != nil {
				restoreErr = tunRollback()
			} else if hadTUN {
				if !d.tunVerified() {
					return fmt.Errorf("原 TUN 未确认恢复")
				}
			} else {
				restoreErr = d.restoreEmbeddedWithLAN(previousRaw, settings)
			}
			if restoreErr == nil {
				restoreErr = d.restorePreviousProxy(settings, previousProxy)
			}
			return restoreErr
		}
		reject := func(cause error) {
			restoreErr := rollback()
			d.emitStatus(ctx)
			if restoreErr != nil {
				writeError(w, 500, "覆写未保存，原网络状态未完整恢复")
				return
			}
			writeError(w, 409, "覆写未生效，原运行状态已恢复："+cause.Error())
		}
		if applyNow {
			previousRaw = d.engine.CurrentConfig()
			if len(previousRaw) == 0 {
				writeError(w, http.StatusConflict, "无法取得当前运行配置的回退副本，覆写未应用")
				return
			}
			nextRaw, buildErr := d.buildPolicyConfig(ctx, active, activeRoute, settings, next, profiles)
			if buildErr != nil {
				writeError(w, 400, buildErr.Error())
				return
			}
			if d.tunSession == nil && bytes.Equal(previousRaw, nextRaw) {
				applyNow = false
			} else {
				previousProxy = d.sysproxy.Current()
				if err = d.sysproxy.Restore(); err != nil {
					writeError(w, 409, "覆写前无法恢复系统代理")
					return
				}
				if d.tunSession != nil {
					tunRollback, err = d.applyEmbeddedTUN(ctx, nextRaw, directRouting(activeRoute))
				} else {
					err = d.restoreEmbeddedWithLAN(nextRaw, settings)
				}
				if err == nil {
					err = d.verifyLocalProxy(ctx, settings)
				}
				if err == nil && (previousProxy.Enabled || d.tunSession != nil) {
					err = d.verifyRunningPath(ctx, settings)
				}
				if err != nil {
					reject(err)
					return
				}
			}
		}
		next.Revision++
		if err = d.repo.SavePolicy(ctx, next); err != nil {
			if applyNow {
				reject(err)
				return
			}
			writeError(w, 500, "保存覆写失败")
			return
		}
		finishMembers(true)
		if applyNow && previousProxy.Enabled {
			if err = d.sysproxy.Apply(previousProxy); err != nil {
				d.emitStatus(ctx)
				writeError(w, 500, "覆写已保存，但重新启用系统代理失败")
				return
			}
		}
		d.appendLog("info", "policy", fmt.Sprintf("已保存覆写 v%d：%d 个代理组，%d 条规则", next.Revision, len(next.Groups), len(next.Rules)))
		d.emitStatus(ctx)
		writeJSON(w, http.StatusOK, next)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// readPolicyInput is shared by starting and compiling a preview to keep both
// paths consistent. It never reads secrets outside the actual local repository.
func (d *Daemon) readPolicyInput(ctx context.Context) (storage.PolicyDocument, []storage.Profile, error) {
	p, err := d.repo.LoadPolicy(ctx)
	if err != nil {
		return p, nil, err
	}
	profiles, err := d.repo.ListProfiles(ctx, 0)
	return p, profiles, err
}

func (d *Daemon) protectedProfileIDs(ctx context.Context) (map[int64]bool, error) {
	p, err := d.repo.LoadPolicy(ctx)
	if err != nil {
		return nil, err
	}
	protected := p.ReferencedProfileIDs()
	running := d.engine.Running()
	d.mu.RLock()
	if running && d.activeProfile != nil {
		protected[d.activeProfile.ID] = true
	}
	d.mu.RUnlock()
	return protected, nil
}

// reconcileActiveProfileSetting clears or re-points settings.ActiveProfileID if
// a stopped node was removed by deletion or subscription refresh.
func (d *Daemon) reconcileActiveProfileSetting(ctx context.Context) {
	s, err := d.repo.LoadSettings(ctx)
	if err != nil || s.ActiveProfileID <= 0 {
		return
	}
	if _, err := d.repo.GetProfile(ctx, s.ActiveProfileID); err == nil {
		return
	}
	profiles, _ := d.repo.ListProfiles(ctx, 0)
	if len(profiles) > 0 {
		s.ActiveProfileID = profiles[0].ID
	} else {
		s.ActiveProfileID = 0
	}
	_ = d.repo.SaveSettings(ctx, s)
}
