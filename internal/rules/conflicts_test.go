package rules

import (
	"testing"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

func TestAnalyzeConflictsShadowedAndCrossLayer(t *testing.T) {
	s := config.Default()
	s.CoreMode = config.CoreModeRule
	s.Rules = []config.RuleItem{
		{Type: "suffix", Value: "google.com", Target: "PROXY", Enabled: true},
		{Type: "domain", Value: "play.google.com", Target: "下载加速", Enabled: true}, // shadowed by suffix google.com
		{Type: "suffix", Value: "example.com", Target: "PROXY", Enabled: true},
		{Type: "suffix", Value: "example.com", Target: "DIRECT", Enabled: true}, // shadowed exact dup with different target
	}
	s.SceneRules = []config.SceneRuleSpec{
		{ID: "s1", Name: "Play商店", Enabled: true, Target: "PLAY-低延迟", Domains: []string{"play.google.com", "play-fe.googleapis.com"}},
		{ID: "s2", Name: "视频", Enabled: true, Target: "PROXY", Domains: []string{"play-fe.googleapis.com", "googlevideo.com"}},
	}
	s.Normalize()

	rep := AnalyzeConflicts(s)
	if rep.Shadowed < 2 {
		t.Fatalf("expected at least 2 shadowed items, got %+v", rep)
	}
	foundCustomScene := false
	foundSceneScene := false
	for _, it := range rep.Items {
		if it.Kind == "custom_vs_scene" && it.Subject == "play.google.com" && it.WinnerTo == "PROXY" {
			foundCustomScene = true
		}
		if it.Kind == "scene_vs_scene" && it.Subject == "play-fe.googleapis.com" {
			foundSceneScene = true
		}
	}
	if !foundCustomScene || !foundSceneScene {
		t.Fatalf("expected custom_vs_scene and scene_vs_scene detections, got %+v", rep.Items)
	}

	// Direct mode note present
	s.CoreMode = config.CoreModeDirect
	rep2 := AnalyzeConflicts(s)
	if rep2.ModeNote == "" {
		t.Fatalf("expected mode_note when CoreMode is direct")
	}
}
