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
	if manifest.Version != 1 || len(manifest.Fonts) == 0 || len(manifest.Backgrounds) == 0 || len(manifest.Presets) == 0 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	url, _ := manifest.Fonts[0]["fileUrl"].(string)
	if !strings.HasPrefix(url, "https://api.example.com/api/assets/files/") {
		t.Fatalf("font url not rewritten: %q", url)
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
