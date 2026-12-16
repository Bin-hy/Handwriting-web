package api

import (
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"strings"

	"handwriting/web/backend/internal/handwriting/assets"
	"handwriting/web/backend/internal/platform/httpx"
)

func init() {
	_ = mime.AddExtensionType(".ttf", "font/ttf")
	_ = mime.AddExtensionType(".otf", "font/otf")
	_ = mime.AddExtensionType(".ttc", "font/collection")
	_ = mime.AddExtensionType(".webp", "image/webp")
}

// AssetManifest serves the curated asset pack manifest, rewriting relative
// asset URLs to the configured public API base (and fonts to the font CDN)
// for cross-origin deployments.
func (h *Handlers) AssetManifest(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(assets.BuiltinFS(), "manifest.json")
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "ASSET_MANIFEST_FAILED", "资产清单不可用")
		return
	}
	if h.fonts == nil && h.publicBase == "" && h.fontCDNBase == "" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data)
		return
	}
	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "ASSET_MANIFEST_FAILED", "资产清单损坏")
		return
	}
	if h.fonts != nil {
		if fonts, _, err := h.fonts.Get(r.Context()); err == nil {
			var items []any
			if json.Unmarshal(fonts, &items) == nil && len(items) > 0 {
				manifest["fonts"] = items
			}
		}
	}
	for _, group := range []string{"fonts", "printFonts", "backgrounds", "presets"} {
		items, _ := manifest[group].([]any)
		for _, item := range items {
			obj, _ := item.(map[string]any)
			for _, key := range []string{"fileUrl", "previewUrl", "thumbUrl", "url"} {
				value, ok := obj[key].(string)
				if !ok {
					continue
				}
				switch {
				case strings.HasPrefix(value, "/api/"):
					obj[key] = h.publicBase + value
				case strings.HasPrefix(value, "/fonts/") && h.fontCDNBase != "":
					obj[key] = h.fontCDNBase + value
				}
			}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_ = json.NewEncoder(w).Encode(manifest)
}

// AssetFile serves embedded built-in fonts, papers and presets.
func (h *Handlers) AssetFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if strings.HasSuffix(r.URL.Path, ".json") {
		w.Header().Set("Cache-Control", "no-cache")
	}
	fileServer := http.StripPrefix("/api/assets/files/", http.FileServer(http.FS(assets.BuiltinFS())))
	fileServer.ServeHTTP(w, r)
}
