package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testManifest struct {
	Version     int              `json:"version"`
	Fonts       []map[string]any `json:"fonts"`
	Backgrounds []map[string]any `json:"backgrounds"`
	Presets     []map[string]any `json:"presets"`
}

func readTestManifest(t *testing.T, h *Handlers) testManifest {
	t.Helper()
	rec := httptest.NewRecorder()
	h.AssetManifest(rec, httptest.NewRequest(http.MethodGet, "/api/assets/manifest", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var manifest testManifest
	if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if manifest.Version != 2 || len(manifest.Fonts) == 0 || len(manifest.Backgrounds) == 0 || len(manifest.Presets) == 0 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	return manifest
}

func TestAssetManifestRewritesFontCDNBase(t *testing.T) {
	h := &Handlers{publicBase: "https://api.example.com", fontCDNBase: "https://cdn.example.com"}
	manifest := readTestManifest(t, h)

	var cdnFonts int
	for _, font := range manifest.Fonts {
		fileURL, _ := font["fileUrl"].(string)
		previewURL, _ := font["previewUrl"].(string)
		if strings.HasPrefix(fileURL, "https://cdn.example.com/fonts/") {
			cdnFonts++
		}
		if !strings.HasPrefix(previewURL, "https://api.example.com/api/assets/files/") {
			t.Fatalf("preview url not rewritten: %q", previewURL)
		}
	}
	if cdnFonts != 10 {
		t.Fatalf("cdn font count = %d, want 10", cdnFonts)
	}
	bgURL, _ := manifest.Backgrounds[0]["fileUrl"].(string)
	if !strings.HasPrefix(bgURL, "https://api.example.com/api/assets/files/") {
		t.Fatalf("background url not rewritten: %q", bgURL)
	}
}

func TestAssetManifestKeepsFontsRelativeWithoutCDN(t *testing.T) {
	h := &Handlers{publicBase: "https://api.example.com"}
	manifest := readTestManifest(t, h)

	var relativeFonts int
	for _, font := range manifest.Fonts {
		fileURL, _ := font["fileUrl"].(string)
		if strings.HasPrefix(fileURL, "/fonts/") {
			relativeFonts++
		}
	}
	if relativeFonts != 10 {
		t.Fatalf("relative font count = %d, want 10", relativeFonts)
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

type fakeFontProvider struct {
	fonts []byte
	err   error
}

func (f *fakeFontProvider) Get(ctx context.Context) (json.RawMessage, int64, error) {
	return f.fonts, 1, f.err
}

func TestAssetManifestUsesProviderFonts(t *testing.T) {
	h := &Handlers{
		publicBase: "https://api.example.com", fontCDNBase: "https://cdn.example.com",
		fonts: &fakeFontProvider{fonts: []byte(`[{"id":"demo","fileUrl":"/fonts/demo/Demo.ttf?v=abcd1234","previewUrl":"/fonts/demo/preview.png?v=abcd1234"}]`)},
	}
	manifest := readTestManifest(t, h)
	if len(manifest.Fonts) != 1 {
		t.Fatalf("fonts = %d", len(manifest.Fonts))
	}
	if got := manifest.Fonts[0]["fileUrl"]; got != "https://cdn.example.com/fonts/demo/Demo.ttf?v=abcd1234" {
		t.Fatalf("fileUrl = %v", got)
	}
	if got := manifest.Fonts[0]["previewUrl"]; got != "https://cdn.example.com/fonts/demo/preview.png?v=abcd1234" {
		t.Fatalf("previewUrl = %v", got)
	}
	if len(manifest.Backgrounds) == 0 || len(manifest.Presets) == 0 {
		t.Fatal("backgrounds/presets were dropped")
	}
}

func TestAssetManifestFallsBackOnProviderError(t *testing.T) {
	h := &Handlers{
		publicBase: "https://api.example.com", fontCDNBase: "https://cdn.example.com",
		fonts: &fakeFontProvider{err: context.DeadlineExceeded},
	}
	manifest := readTestManifest(t, h)
	if len(manifest.Fonts) != 14 {
		t.Fatalf("fonts = %d", len(manifest.Fonts))
	}
}

func TestAssetManifestFallsBackOnEmptyProvider(t *testing.T) {
	h := &Handlers{fonts: &fakeFontProvider{fonts: []byte(`[]`)}}
	manifest := readTestManifest(t, h)
	if len(manifest.Fonts) != 14 {
		t.Fatalf("fonts = %d", len(manifest.Fonts))
	}
}
