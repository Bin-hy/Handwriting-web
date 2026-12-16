package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/handwriting/assets"
	"handwriting/web/backend/internal/handwriting/domain"
	"handwriting/web/backend/internal/handwriting/importjob"
	"handwriting/web/backend/internal/handwriting/job"
	licensesvc "handwriting/web/backend/internal/license/service"
	"handwriting/web/backend/internal/platform/httpx"
)

type ImportService interface {
	CreateImport(ctx context.Context, req importjob.CreateImportRequest) (*domain.ImportJob, error)
	GetImport(ctx context.Context, id string) (*domain.ImportJob, error)
	PageURLs(ctx context.Context, j *domain.ImportJob) ([]importjob.PageURL, error)
}

type Handlers struct {
	assets         *assets.Service
	jobs           *job.Service
	imports        ImportService
	publicBase     string
	fontCDNBase    string
	fonts          FontManifestProvider
	importMaxBytes int
	importLimiter  *ipLimiter
	importWindow   time.Duration
}

type FontManifestProvider interface {
	Get(ctx context.Context) (json.RawMessage, int64, error)
}

func NewHandlers(assetSvc *assets.Service, jobSvc *job.Service, importSvc ImportService,
	publicBase, fontCDNBase string, fonts FontManifestProvider, importMaxBytes, importRateLimit int) *Handlers {
	return &Handlers{
		assets:         assetSvc,
		jobs:           jobSvc,
		imports:        importSvc,
		publicBase:     strings.TrimRight(publicBase, "/"),
		fontCDNBase:    strings.TrimRight(fontCDNBase, "/"),
		fonts:          fonts,
		importMaxBytes: importMaxBytes,
		importLimiter:  newIPLimiter(importRateLimit, time.Hour),
		importWindow:   time.Hour,
	}
}

type assetResponse struct {
	AssetID   string `json:"asset_id"`
	Kind      string `json:"kind"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
	Mime      string `json:"mime"`
}

func (h *Handlers) UploadAsset(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(assets.MaxUploadBytes + (1 << 20)); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_FILE", "上传文件过大或格式错误")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_FILE", "缺少 file 字段")
		return
	}
	defer file.Close()
	asset, err := h.assets.Upload(r.Context(), r.FormValue("kind"), header.Filename, file)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "UPLOAD_FAILED", err.Error())
		return
	}
	resp := assetResponse{AssetID: asset.ID, Kind: asset.Kind, SizeBytes: asset.SizeBytes, Mime: asset.Mime}
	if len(asset.SHA256) > 0 {
		resp.SHA256 = fmt.Sprintf("%x", asset.SHA256)
	}
	httpx.JSON(w, http.StatusCreated, resp)
}

type exportResponse struct {
	JobID        string     `json:"job_id"`
	Status       string     `json:"status"`
	Pages        int        `json:"pages"`
	Format       string     `json:"format"`
	FileName     string     `json:"file_name"`
	ErrorCode    *string    `json:"error_code,omitempty"`
	ErrorMessage *string    `json:"error_message,omitempty"`
	PDFSizeBytes *int64     `json:"pdf_size_bytes,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	DownloadURL  string     `json:"download_url,omitempty"`
}

func toExportResponse(j *domain.ExportJob, downloadURL string) exportResponse {
	format := j.Format
	if format == "" {
		format = "pdf"
	}
	name := "handwrite.pdf"
	if format == "png_zip" {
		name = "handwrite-png.zip"
	}
	return exportResponse{
		JobID: j.ID, Status: string(j.Status), Pages: j.Pages, Format: format, FileName: name,
		ErrorCode: j.ErrorCode, ErrorMessage: j.ErrorMessage, PDFSizeBytes: j.PDFSizeBytes,
		CreatedAt: j.CreatedAt, FinishedAt: j.FinishedAt, DownloadURL: downloadURL,
	}
}

func (h *Handlers) CreateExport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req job.CreateExportRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	req.IP = clientIP(r)
	req.UserAgent = r.UserAgent()
	if req.IdempotencyKey == "" {
		req.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	}
	j, err := h.jobs.CreateExport(r.Context(), req)
	if err != nil {
		writeExportError(w, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, toExportResponse(j, ""))
}

func (h *Handlers) GetExport(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "id")
	j, err := h.jobs.GetJob(r.Context(), jobID)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "任务不存在")
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询任务失败")
		return
	}
	var downloadURL string
	if j.Status == domain.JobSucceeded {
		downloadURL, _ = h.jobs.DownloadURL(r.Context(), jobID)
	}
	httpx.JSON(w, http.StatusOK, toExportResponse(j, downloadURL))
}

func (h *Handlers) DownloadURL(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "id")
	url, err := h.jobs.DownloadURL(r.Context(), jobID)
	if errors.Is(err, job.ErrNotReady) {
		httpx.Error(w, http.StatusConflict, "NOT_READY", "任务尚未完成")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "任务不存在")
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "签发下载地址失败")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"url": url, "expires_in": 900})
}

func (h *Handlers) ValidateKey(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		Key   string `json:"key"`
		Pages int    `json:"pages"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	ent, err := h.jobs.Validate(r.Context(), req.Key, req.Pages)
	if err != nil {
		writeExportError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, ent)
}

func writeExportError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, licensesvc.ErrInvalidKeyFormat):
		httpx.Error(w, http.StatusBadRequest, "INVALID_KEY", "密钥格式无效")
	case errors.Is(err, licensesvc.ErrKeyNotFound):
		httpx.Error(w, http.StatusNotFound, "KEY_NOT_FOUND", "密钥不存在")
	case errors.Is(err, licensesvc.ErrKeyRevoked):
		httpx.Error(w, http.StatusForbidden, "KEY_REVOKED", "密钥已撤销")
	case errors.Is(err, licensesvc.ErrKeyExpired):
		httpx.Error(w, http.StatusForbidden, "KEY_EXPIRED", "密钥已过期")
	case errors.Is(err, licensesvc.ErrKeyExhausted):
		httpx.Error(w, http.StatusForbidden, "KEY_EXHAUSTED", "密钥次数已用尽")
	case errors.Is(err, licensesvc.ErrKeyBusy):
		httpx.Error(w, http.StatusConflict, "KEY_BUSY", "密钥正在使用中，请稍后重试")
	case errors.Is(err, licensesvc.ErrDailyExportLimit):
		w.Header().Set("Retry-After", "3600")
		httpx.Error(w, http.StatusTooManyRequests, "DAILY_EXPORT_LIMIT", "今日导出次数已达上限")
	case errors.Is(err, licensesvc.ErrDailyPageLimit):
		w.Header().Set("Retry-After", "3600")
		httpx.Error(w, http.StatusTooManyRequests, "DAILY_PAGE_LIMIT", "今日导出页数已达上限")
	case errors.Is(err, licensesvc.ErrPageLimit), errors.Is(err, licensesvc.ErrInvalidPages):
		httpx.Error(w, http.StatusBadRequest, "PAGE_LIMIT", "页数超出限制")
	case errors.Is(err, licensesvc.ErrIdempotencyConflict):
		httpx.Error(w, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "幂等键冲突")
	case errors.Is(err, job.ErrAssetsNotFound):
		httpx.Error(w, http.StatusBadRequest, "ASSETS_NOT_FOUND", "部分资产不存在")
	case errors.Is(err, job.ErrInvalidFormat):
		httpx.Error(w, http.StatusBadRequest, "INVALID_FORMAT", "导出格式仅支持 pdf 或 png_zip")
	case errors.Is(err, job.ErrInvalidParamsFmt):
		httpx.Error(w, http.StatusBadRequest, "INVALID_PARAMS_FORMAT", "参数格式无效")
	case errors.Is(err, job.ErrInvalidLocalRequest):
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求参数无效")
	case errors.Is(err, job.ErrGrantNotFound):
		httpx.Error(w, http.StatusNotFound, "GRANT_NOT_FOUND", "本地导出授权不存在")
	case errors.Is(err, job.ErrGrantExpired):
		httpx.Error(w, http.StatusGone, "GRANT_EXPIRED", "本地导出授权已过期")
	case errors.Is(err, job.ErrGrantTokenInvalid):
		httpx.Error(w, http.StatusForbidden, "GRANT_TOKEN_INVALID", "本地导出授权校验失败")
	case errors.Is(err, job.ErrGrantConflict):
		httpx.Error(w, http.StatusConflict, "GRANT_CONFLICT", "本地导出授权状态冲突")
	default:
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "服务内部错误")
	}
}

func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		first := strings.TrimSpace(strings.Split(forwarded, ",")[0])
		if first != "" {
			return first
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
