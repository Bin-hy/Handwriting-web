package fontcat

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPresetReferencesMatchManifest(t *testing.T) {
	data, err := os.ReadFile("../../handwriting/assets/builtin/manifest.json")
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var m struct {
		Presets []struct {
			ID     string `json:"id"`
			FontID string `json:"fontId"`
		} `json:"presets"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if len(m.Presets) != len(presetFonts) {
		t.Fatalf("preset count = %d, table has %d", len(m.Presets), len(presetFonts))
	}
	for _, p := range m.Presets {
		if got := presetFonts[p.ID]; got != p.FontID {
			t.Fatalf("preset %s font = %q, want %q", p.ID, got, p.FontID)
		}
	}
}

func TestReferencedPresets(t *testing.T) {
	got := ReferencedPresets("zhongqi-wujiarui")
	if len(got) != 1 || got[0] != "wujiarui-a4" {
		t.Fatalf("refs = %v", got)
	}
	got[0] = "mutated"
	if again := ReferencedPresets("zhongqi-wujiarui"); again[0] != "wujiarui-a4" {
		t.Fatalf("result aliases internal state: %v", again)
	}
}
