package components

import (
	"strconv"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"veyra/internal/ui/theme"
)

// CardSurface styles normal content cards while keeping the fill fully opaque.
// Tables and inputs must not be drawn through an activated wallpaper material.
func CardSurface(b ui.Box, t theme.Tokens) ui.Box {
	return b.Radius(t.CardRadius).Background(t.BgCard).Border(1, t.Border).Shadow(t.CardShadow)
}

// SidebarSurface is a raised navigation rail with a bright rim and a subtle
// surface sheen. The only transparency comes from the real native backdrop
// reported to the window; the gradient is simply surface shading, not blur.
func SidebarSurface(b ui.Box, t theme.Tokens) ui.Box {
	b = b.Radius(t.SidebarRadius).Background(t.BgSidebar)
	if t.Style != theme.StyleClassic {
		b = b.Border(1, t.ShellBorder).Shadow(t.SidebarShadow)
		if t.Style == theme.StyleGlass {
			b = b.Gradient(ui.Angle(180), t.EdgeHighlight.WithAlpha(0.08), gfx.Color{})
		}
	}
	return b
}

func reducedMotion(t theme.Tokens) bool {
	canvas := ui.CurrentFrame().Canvas()
	return t.ReduceMotion || canvas.ReduceMotion() || !canvas.HasClock()
}

func navIconPose(hovered, pressed, active, collapsed bool, style theme.Style) gfx.Pose {
	pose := gfx.Pose{Scale: 1}
	if style == theme.StyleClassic {
		if pressed {
			pose.Scale = 0.96
		}
		return pose
	}
	if active {
		pose.Offset.Y = -0.5
	}
	if hovered {
		pose.Scale = 1.06
		if collapsed {
			pose.Scale = 1.12
		}
		pose.Offset.Y = -1.0
	}
	if pressed {
		pose.Scale = 0.93
		pose.Offset.Y = 0
	}
	return pose
}

const metricDuration = 170 * time.Millisecond

// MetricTween is a pure, bounded interpolation of nonnegative telemetry.
// It never overshoots the reported value or creates timers. A new target
// arriving mid-transition starts from the visible interpolated value.
type MetricTween struct {
	initialized  bool
	from, target int64
	start        time.Time
}

func (m *MetricTween) sample(now time.Time) (int64, bool) {
	if !m.initialized || m.from == m.target {
		return m.target, false
	}
	elapsed := now.Sub(m.start)
	if elapsed <= 0 {
		return m.from, true
	}
	if elapsed >= metricDuration {
		return m.target, false
	}
	p := float64(elapsed) / float64(metricDuration)
	// Cubic ease-out. Never use spring overshoot for actual telemetry.
	eased := 1 - (1-p)*(1-p)*(1-p)
	if eased >= 1 {
		return m.target, false
	}
	delta := m.target - m.from
	return m.from + int64(float64(delta)*eased), true
}

func (m *MetricTween) Value(target int64, now time.Time, reduce bool) (int64, bool) {
	if target < 0 {
		target = 0
	}
	if !m.initialized || reduce {
		m.initialized = true
		m.from, m.target, m.start = target, target, now
		return target, false
	}
	current, _ := m.sample(now)
	if target != m.target {
		m.from, m.target, m.start = current, target, now
	}
	return m.sample(now)
}

// AnimatedMetric declares one metric with persistent Viva state, and requests
// a frame only during a finite interpolation. Call with a stable unique
// key (per view), e.g. AnimatedMetric("download", bps, t, theme.FormatRate).
func AnimatedMetric(key string, target int64, t theme.Tokens, format func(int64) string) ui.Box {
	if format == nil {
		format = func(v int64) string { return strconv.FormatInt(v, 10) }
	}
	state := ui.State[MetricTween]("metric-" + key)
	canvas := ui.CurrentFrame().Canvas()
	value, active := state.Value(target, time.Unix(0, int64(canvas.Now())), t.ReduceMotion || canvas.ReduceMotion() || !canvas.HasClock())
	if active {
		canvas.RequestFrameIn(16 * time.Millisecond)
	}
	ui.Key(key)
	return ui.Text(format(value)).Mono()
}

// AnimatedWidth provides an event-driven sidebar expansion using Viva's own
// canvas animation scheduler. The caller keeps the same key across expand,
// collapse and hover; the child layout follows the returned width.
func AnimatedWidth(key string, target float32, t theme.Tokens) float32 {
	if reducedMotion(t) {
		return target
	}
	ui.Key(key)
	return ui.CurrentFrame().Canvas().Animate(ui.ID(), 0, target, t.HoverMotion())
}

// ConfirmedSuccess declares a compact success chip only after the caller has
// received an authoritative successful result. Never use pending/optimistic
// state here. The stable key makes its entrance finite and event-driven.
func ConfirmedSuccess(key, label string, confirmed bool, t theme.Tokens) {
	if !confirmed {
		return
	}
	ui.Key(key)
	chip := ui.Row().Items(ui.Center).Gap(6).PadY(4).PadX(9).Radius(t.ControlRadius).
		Background(t.SuccessSoft).Border(1, t.Success.WithAlpha(0.5)).Shrink(0)
	if !reducedMotion(t) {
		chip = chip.Presence(gfx.Presence{
			Motion: gfx.Motion{Duration: 180 * time.Millisecond, Easing: gfx.EaseOut},
			Fade:   true, Scale: 0.94, SlideIn: gfx.Point{Y: 3},
		})
	}
	chip.Children(func() {
		ui.Row().Size(6, 6).Radius(999).Background(t.Success).Shrink(0)
		ui.Text(label).FontSize(ui.PageTheme().Metrics.ScaledText(11)).Weight(gfx.WeightSemibold).Color(t.TextPrimary)
	})
}
