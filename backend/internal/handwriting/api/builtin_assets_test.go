package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAssetManifestRewritesPublicBase(t *testing.T) {
	h := &Handlers{publicBase: "https://api.example.com"}
	rec := httptest.NewRecorder()
	h.AssetManifest(rec, httptest.NewRequest(http.MethodGet, "/api/assets/manifest", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var manifest struct {
		Version     int              `json:"version"`
		Fonts       []map[string]any `json:"fonts"`
		Backgrounds []map[string]any `json:"backgrounds"`
		Presets     []map[string]any `json:"presets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if manifest.Version != 2 || len(manifest.Fonts) == 0 || len(manifest.Backgrounds) == 0 || len(manifest.Presets) == 0 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	var staticFonts int
	for _, font := range manifest.Fonts {
		fileURL, _ := font["fileUrl"].(string)
		previewURL, _ := font["previewUrl"].(string)
		if strings.HasPrefix(fileURL, "/fonts/") {
			staticFonts++
		}
		if strings.HasPrefix(fileURL, "https://api.example.com/fonts/") {
			t.Fatalf("static font url must stay relative: %q", fileURL)
		}
		if !strings.HasPrefix(previewURL, "https://api.example.com/api/assets/files/") {
			t.Fatalf("preview url not rewritten: %q", previewURL)
		}
	}
	if staticFonts != 10 {
		t.Fatalf("static font count = %d, want 10", staticFonts)
	}
	bgURL, _ := manifest.Backgrounds[0]["fileUrl"].(string)
	if !strings.HasPrefix(bgURL, "https://api.example.com/api/assets/files/") {
		t.Fatalf("background url not rewritten: %q", bgURL)
	}
}

func TestAssetFileServesFont(t *testing.T) {
	h := &Handlers{}
	req := httptest.NewRequest(http.MethodGet, "/api/assets/files/fonts/ma-shan-zheng/MaShanZheng-Regular.ttf", nil)
	rec := httptest.NewRecorder()
	h.AssetFile(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Body.Len() < 1000 {
		t.Fatalf("font body too small: %d", rec.Body.Len())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "font") {
		t.Fatalf("content type = %q", ct)
	}
}
