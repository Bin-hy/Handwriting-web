package admin

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/license/fontcat"
	"handwriting/web/backend/internal/license/service"
	"handwriting/web/backend/internal/license/store"
	"handwriting/web/backend/internal/platform/httpx"
)

const adminPreviewTTL = 10 * time.Minute

type fontDTO struct {
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	Family            string     `json:"family"`
	Tags              []string   `json:"tags"`
	LicenseName       string     `json:"license_name"`
	LicenseURL        string     `json:"license_url"`
	LicenseSPDX       string     `json:"license_spdx"`
	Source            string     `json:"source"`
	Status            string     `json:"status"`
	FileName          string     `json:"file_name"`
	FileSHA256        string     `json:"file_sha256"`
	FileSize          int64      `json:"file_size"`
	PreviewURL        string     `json:"preview_url"`
	ReferencedPresets []string   `json:"referenced_presets"`
	SortOrder         int        `json:"sort_order"`
	PublishedAt       *time.Time `json:"published_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type fontMetaRequest struct {
	Name        string   `json:"name"`
	Family      string   `json:"family"`
	Tags        []string `json:"tags"`
	LicenseName string   `json:"license_name"`
	LicenseURL  string   `json:"license_url"`
	LicenseSPDX string   `json:"license_spdx"`
}

func (r fontMetaRequest) input() service.FontMetaInput {
	return service.FontMetaInput{
		Name: r.Name, Family: r.Family, Tags: r.Tags,
		LicenseName: r.LicenseName, LicenseURL: r.LicenseURL, LicenseSPDX: r.LicenseSPDX,
	}
}

func (h *Handlers) fontDTO(r *http.Request, f *domain.FontAsset, refs []string) fontDTO {
	tags := f.Tags
	if tags == nil {
		tags = []string{}
	}
	if refs == nil {
		refs = []string{}
	}
	return fontDTO{
		ID: f.ID, Name: f.Name, Family: f.Family, Tags: tags,
		LicenseName: f.LicenseName, LicenseURL: f.LicenseURL, LicenseSPDX: f.LicenseSPDX,
		Source: string(f.Source), Status: string(f.Status),
		FileName: f.FileName, FileSHA256: f.FileSHA256, FileSize: f.FileSize,
		PreviewURL: h.fontPreviewURL(r, f), ReferencedPresets: refs,
		SortOrder: f.SortOrder, PublishedAt: f.PublishedAt, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}
}

func (h *Handlers) fontPreviewURL(r *http.Request, f *domain.FontAsset) string {
	if f.PreviewKey != "" && h.fontObjects != nil {
		if u, _, err := h.fontObjects.PresignGet(r.Context(), f.PreviewKey, adminPreviewTTL); err == nil {
			return u
		}
	}
	if f.IsBuiltin() {
		return strings.TrimRight(h.publicAPIBase, "/") + "/api/assets/files/fonts/" + f.ID + "/preview.png"
	}
	return ""
}

func fontAuditView(f *domain.FontAsset) map[string]any {
	return map[string]any{
		"name": f.Name, "family": f.Family, "tags": f.Tags,
		"source": string(f.Source), "status": string(f.Status),
		"file_sha256": f.FileSHA256, "preview_sha256": f.PreviewSHA256,
	}
}

func writeFontError(w http.ResponseWriter, err error) {
	var refErr *service.FontReferencedError
	switch {
	case errors.Is(err, service.ErrFontNotFound):
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "字体不存在")
	case errors.As(err, &refErr):
		httpx.Error(w, http.StatusConflict, "FONT_REFERENCED", "该字体被精选方案引用，无法下线："+strings.Join(refErr.Presets, "、"))
	case errors.Is(err, service.ErrFontInvalid):
		httpx.Error(w, http.StatusBadRequest, "INVALID_FONT", "字体参数不合法（名称、标签、授权、文件类型或大小）")
	case errors.Is(err, service.ErrFontBuiltin):
		httpx.Error(w, http.StatusConflict, "FONT_BUILTIN", "内置字体文件不可修改")
	case errors.Is(err, service.ErrFontPublishedLocked):
		httpx.Error(w, http.StatusConflict, "FONT_PUBLISHED", "已发布字体需先下线再替换文件或预览")
	case errors.Is(err, service.ErrFontNotPublishable):
		httpx.Error(w, http.StatusConflict, "FONT_NOT_PUBLISHABLE", "字体尚未满足发布条件，请检查元数据、文件与预览")
	case errors.Is(err, service.ErrFontNotDeletable):
		httpx.Error(w, http.StatusConflict, "FONT_NOT_DELETABLE", "仅草稿字体可删除")
	case errors.Is(err, service.ErrFontUploadBusy):
		httpx.Error(w, http.StatusConflict, "UPLOAD_BUSY", "该字体已有进行中的上传，请稍后再试")
	case errors.Is(err, service.ErrFontUploadKey):
		httpx.Error(w, http.StatusBadRequest, "INVALID_UPLOAD_KEY", "上传对象路径不合法")
	default:
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "字体操作失败，请稍后重试")
	}
}

func (h *Handlers) ListFonts(w http.ResponseWriter, r *http.Request) {
	filter := store.FontFilter{Query: strings.TrimSpace(r.URL.Query().Get("q"))}
	if status := strings.TrimSpace(r.URL.Query().Get("status")); status != "" {
		if !domain.ValidFontStatus(domain.FontStatus(status)) {
			httpx.Error(w, http.StatusBadRequest, "INVALID_STATUS", "状态必须是 draft、published 或 offline")
			return
		}
		filter.Status = domain.FontStatus(status)
	}
	fonts, err := h.fonts.List(r.Context(), filter)
	if err != nil {
		writeFontError(w, err)
		return
	}
	out := make([]fontDTO, 0, len(fonts))
	for _, f := range fonts {
		out = append(out, h.fontDTO(r, f, nil))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handlers) GetFont(w http.ResponseWriter, r *http.Request) {
	f, err := h.fonts.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeFontError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, h.fontDTO(r, f, fontcat.ReferencedPresets(f.ID)))
}

func (h *Handlers) CreateFont(w http.ResponseWriter, r *http.Request) {
	var req fontMetaRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	f, err := h.fonts.CreateDraft(r.Context(), req.input())
	if err != nil {
		writeFontError(w, err)
		return
	}
	_ = h.audit(r.Context(), r, "", "font.create", "font", f.ID, nil, fontAuditView(f))
	httpx.JSON(w, http.StatusCreated, h.fontDTO(r, f, nil))
}

func (h *Handlers) UpdateFont(w http.ResponseWriter, r *http.Request) {
	var req fontMetaRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	f, err := h.fonts.UpdateMeta(r.Context(), chi.URLParam(r, "id"), req.input())
	if err != nil {
		writeFontError(w, err)
		return
	}
	_ = h.audit(r.Context(), r, "", "font.update", "font", f.ID, nil, fontAuditView(f))
	httpx.JSON(w, http.StatusOK, h.fontDTO(r, f, fontcat.ReferencedPresets(f.ID)))
}

func (h *Handlers) RequestFontUpload(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind     string `json:"kind"`
		Filename string `json:"filename"`
		Size     int64  `json:"size"`
		SHA256   string `json:"sha256"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	ticket, err := h.fonts.RequestUpload(r.Context(), chi.URLParam(r, "id"), req.Kind, req.Filename, req.Size, req.SHA256)
	if err != nil {
		writeFontError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"key": ticket.Key, "upload_url": ticket.URL, "expires_at": ticket.ExpiresAt,
	})
}

func (h *Handlers) CompleteFontUpload(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind   string `json:"kind"`
		Key    string `json:"key"`
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	f, err := h.fonts.CompleteUpload(r.Context(), chi.URLParam(r, "id"), req.Kind, req.Key, req.SHA256, req.Size)
	if err != nil {
		writeFontError(w, err)
		return
	}
	_ = h.audit(r.Context(), r, "", "font.upload.complete", "font", f.ID, nil, fontAuditView(f))
	httpx.JSON(w, http.StatusOK, h.fontDTO(r, f, fontcat.ReferencedPresets(f.ID)))
}

func (h *Handlers) PublishFont(w http.ResponseWriter, r *http.Request) {
	f, err := h.fonts.Publish(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeFontError(w, err)
		return
	}
	_ = h.audit(r.Context(), r, "", "font.publish", "font", f.ID, nil, fontAuditView(f))
	httpx.JSON(w, http.StatusOK, h.fontDTO(r, f, fontcat.ReferencedPresets(f.ID)))
}

func (h *Handlers) UnpublishFont(w http.ResponseWriter, r *http.Request) {
	f, err := h.fonts.Unpublish(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeFontError(w, err)
		return
	}
	_ = h.audit(r.Context(), r, "", "font.unpublish", "font", f.ID, nil, fontAuditView(f))
	httpx.JSON(w, http.StatusOK, h.fontDTO(r, f, fontcat.ReferencedPresets(f.ID)))
}

func (h *Handlers) DeleteFont(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.fonts.Delete(r.Context(), id); err != nil {
		writeFontError(w, err)
		return
	}
	_ = h.audit(r.Context(), r, "", "font.delete", "font", id, nil, nil)
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}
