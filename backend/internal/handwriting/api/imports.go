package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/handwriting/importjob"
	"handwriting/web/backend/internal/platform/httpx"
)

type ipLimiter struct {
	mu     sync.Mutex
	hits   map[string]windowHits
	limit  int
	window time.Duration
	now    func() time.Time
}

type windowHits struct {
	start time.Time
	count int
}

func newIPLimiter(limit int, window time.Duration) *ipLimiter {
	if limit <= 0 {
		return nil
	}
	return &ipLimiter{hits: map[string]windowHits{}, limit: limit, window: window, now: time.Now}
}

func (l *ipLimiter) Allow(ip string) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	h := l.hits[ip]
	if h.start.IsZero() || now.Sub(h.start) >= l.window {
		l.hits[ip] = windowHits{start: now, count: 1}
		return true
	}
	if h.count >= l.limit {
		return false
	}
	h.count++
	l.hits[ip] = h
	return true
}

type importResponse struct {
	ID           string              `json:"id"`
	Status       string              `json:"status"`
	Stage        string              `json:"stage,omitempty"`
	Pages        []importjob.PageURL `json:"pages,omitempty"`
	Regions      json.RawMessage     `json:"regions,omitempty"`
	OMMLCount    int                 `json:"ommlCount"`
	ErrorCode    *string             `json:"errorCode"`
	ErrorMessage *string             `json:"errorMessage"`
}

func (h *Handlers) CreateImport(w http.ResponseWriter, r *http.Request) {
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idempotencyKey == "" {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "缺少 Idempotency-Key")
		return
	}
	if !h.importLimiter.Allow(clientIP(r)) {
		w.Header().Set("Retry-After", strconv.Itoa(int(h.importWindow.Seconds())))
		httpx.Error(w, http.StatusTooManyRequests, "RATE_LIMITED", "导入过于频繁，请稍后再试")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, int64(h.importMaxBytes)+(1<<20))
	if err := r.ParseMultipartForm(int64(h.importMaxBytes) + (1 << 20)); err != nil {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "文件超过大小限制")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_FILE", "缺少 file 字段")
		return
	}
	defer file.Close()
	extract, _ := strconv.ParseBool(r.FormValue("extract_regions"))

	job, err := h.imports.CreateImport(r.Context(), importjob.CreateImportRequest{
		Filename: header.Filename, IdempotencyKey: idempotencyKey,
		ExtractRegions: extract, Reader: file,
	})
	if err != nil {
		writeImportError(w, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, importResponse{ID: job.ID, Status: string(job.Status), OMMLCount: job.OMMLCount})
}

func (h *Handlers) GetImport(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	job, err := h.imports.GetImport(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "任务不存在")
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询任务失败")
		return
	}
	resp := importResponse{
		ID: job.ID, Status: string(job.Status), Stage: job.Stage, OMMLCount: job.OMMLCount,
		ErrorCode: job.ErrorCode, ErrorMessage: job.ErrorMessage,
	}
	if job.Status == "succeeded" {
		pages, err := h.imports.PageURLs(r.Context(), job)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "签发页图地址失败")
			return
		}
		resp.Pages = pages
	}
	if len(job.RegionsJSON) > 0 && json.Valid(job.RegionsJSON) {
		resp.Regions = json.RawMessage(job.RegionsJSON)
	}
	httpx.JSON(w, http.StatusOK, resp)
}

func writeImportError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, importjob.ErrUnsupportedType):
		httpx.Error(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_TYPE", "仅支持 PDF 或 DOCX")
	case errors.Is(err, importjob.ErrFileTooLarge):
		httpx.Error(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "文件超过 30MB 限制")
	case errors.Is(err, importjob.ErrInvalidFile):
		httpx.Error(w, http.StatusBadRequest, "INVALID_FILE", "文件为空或已损坏")
	default:
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "创建导入任务失败")
	}
}
