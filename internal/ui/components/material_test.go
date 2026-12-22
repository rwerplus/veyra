package components

import (
	"testing"
	"time"
	"veyra/internal/ui/theme"
)

func TestMetricTweenOnlyAnimatesOnChangedValue(t *testing.T) {
	var tween MetricTween
	start := time.Unix(0, 0)
	v, active := tween.Value(100, start, false)
	if v != 100 || active {
		t.Fatal("initial value should not animate")
	}
	v, active = tween.Value(200, start.Add(time.Second), false)
	if v != 100 || !active {
		t.Fatal("transition must start at the previously displayed value")
	}
	v, active = tween.Value(200, start.Add(time.Second+80*time.Millisecond), false)
	if v <= 100 || v >= 200 || !active {
		t.Fatalf("unexpected interpolation: %d %v", v, active)
	}
	v, active = tween.Value(200, start.Add(2*time.Second), false)
	if v != 200 || active {
		t.Fatal("completed transition continued requesting frames")
	}
	v, active = tween.Value(200, start.Add(3*time.Second), false)
	if v != 200 || active {
		t.Fatal("idle metric requested animation")
	}
}
func TestMetricTweenRetargetAndReduceMotion(t *testing.T) {
	var tween MetricTween
	start := time.Unix(0, 0)
	tween.Value(1000, start, false)
	tween.Value(2000, start.Add(time.Second), false)
	visible, _ := tween.Value(2000, start.Add(time.Second+80*time.Millisecond), false)
	v, active := tween.Value(500, start.Add(time.Second+80*time.Millisecond), false)
	if v != visible || !active {
		t.Fatal("retarget jumped instead of starting from current display")
	}
	v, active = tween.Value(75, start.Add(2*time.Second), true)
	if v != 75 || active {
		t.Fatal("reduced motion did not show exact updated value immediately")
	}
	v, active = tween.Value(-1, start.Add(3*time.Second), true)
	if v != 0 || active {
		t.Fatal("negative telemetry was not clamped")
	}
}
func TestDockPoseKeepsMicroMotionBounded(t *testing.T) {
	rest := navIconPose(false, false, false, true, theme.StyleGlass)
	hover := navIconPose(true, false, false, true, theme.StyleGlass)
	press := navIconPose(true, true, false, true, theme.StyleGlass)
	if rest.Scale != 1 || hover.Scale <= 1 || hover.Scale > 1.12 || press.Scale >= 1 || press.Scale < 0.90 {
		t.Fatalf("dock motion exceeded bounded poses: %+v %+v %+v", rest, hover, press)
	}
}
