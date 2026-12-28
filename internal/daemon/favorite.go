package daemon

import (
	"encoding/json"
	"net/http"
	"slices"
)

func (d *Daemon) handleFavorite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       int64 `json:"id"`
		Favorite bool  `json:"favorite"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || req.ID <= 0 {
		writeError(w, 400, "节点编号无效")
		return
	}
	d.policyMu.Lock()
	defer d.policyMu.Unlock()
	ctx := r.Context()
	if _, err := d.repo.GetProfile(ctx, req.ID); err != nil {
		writeError(w, 404, "节点不存在")
		return
	}
	settings, err := d.repo.LoadSettings(ctx)
	if err != nil {
		writeError(w, 500, "无法读取收藏")
		return
	}
	ids := slices.DeleteFunc(settings.FavoriteIDs, func(id int64) bool { return id == req.ID })
	if req.Favorite {
		ids = append(ids, req.ID)
	}
	settings.FavoriteIDs = ids
	if err := d.repo.SaveSettings(ctx, settings); err != nil {
		writeError(w, 500, "无法保存收藏")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
