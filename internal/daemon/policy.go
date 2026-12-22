package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"veyra/internal/core/builder"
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
	raw, err := builder.Build(builder.BuildInput{Profile: profile, RoutingProfile: rp, RoutingRules: rules, Settings: settings, Policy: policy, PolicyProfiles: profiles})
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
		if err := dec.Decode(&next); err != nil {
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
		// Validate the rule-mode configuration even if the current mode is direct.
		// A dormant invalid policy must not be stored then fail at the next mode switch.
		if active == nil && len(profiles) > 0 {
			p := profiles[0]
			active = &p
		}
		if active != nil {
			ruleProfile := &storage.RoutingProfile{Name: "规则校验", FinalOutbound: "proxy"}
			raw, err := builder.Build(builder.BuildInput{Profile: active, RoutingProfile: ruleProfile, Settings: settings, Policy: next, PolicyProfiles: profiles})
			if err == nil {
				_, err = builder.ParseAndValidate(ctx, raw)
			}
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		var previousRaw []byte
		var tunRollback func() error
		applyNow := running && active != nil && (activeRoute == nil || !activeRoute.IsPreset || activeRoute.Name != "直连模式")
		if applyNow {
			previousRaw = d.engine.CurrentConfig()
			if len(previousRaw) == 0 {
				writeError(w, http.StatusConflict, "无法取得当前运行配置的回退副本，覆写未应用")
				return
			}
			nextRaw, err := d.buildPolicyConfig(ctx, active, activeRoute, settings, next, profiles)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if d.tunSession != nil {
				tunRollback, err = d.applyEmbeddedTUN(ctx, nextRaw, directRouting(activeRoute))
				if err != nil {
					d.emitStatus(ctx)
					d.appendLog("error", "tun", err.Error())
					writeError(w, http.StatusConflict, err.Error())
					return
				}
			} else if bytes.Equal(previousRaw, nextRaw) {
				applyNow = false
			} else if err = d.engine.Reload(context.Background(), nextRaw); err != nil {
				var restoreErr error
				if !bytes.Equal(d.engine.CurrentConfig(), previousRaw) {
					restoreErr = d.engine.Reload(context.Background(), previousRaw)
				}
				d.emitStatus(ctx)
				if restoreErr != nil {
					writeError(w, http.StatusInternalServerError, fmt.Sprintf("应用失败且原配置恢复失败: %v / %v", err, restoreErr))
					return
				}
				writeError(w, http.StatusInternalServerError, "应用失败，原配置已恢复: "+err.Error())
				return
			}
		}
		next.Revision++
		if err = d.repo.SavePolicy(ctx, next); err != nil {
			if applyNow {
				var restoreErr error
				if tunRollback != nil {
					restoreErr = tunRollback()
				} else {
					restoreErr = d.engine.Reload(context.Background(), previousRaw)
				}
				d.emitStatus(ctx)
				if restoreErr != nil {
					writeError(w, http.StatusInternalServerError, "保存失败且原配置恢复失败: "+restoreErr.Error())
					return
				}
			}
			writeError(w, http.StatusInternalServerError, "保存覆写失败: "+err.Error())
			return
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
	s, err := d.repo.LoadSettings(ctx)
	if err != nil {
		return nil, err
	}
	if s.ActiveProfileID > 0 {
		protected[s.ActiveProfileID] = true
	}
	d.mu.RLock()
	if d.activeProfile != nil {
		protected[d.activeProfile.ID] = true
	}
	d.mu.RUnlock()
	return protected, nil
}
