package api

import (
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/handwriting/job"
	"handwriting/web/backend/internal/platform/httpx"
)

type localGrantResponse struct {
	GrantID       string    `json:"grant_id"`
	ReservationID string    `json:"reservation_id"`
	Token         string    `json:"token"`
	Pages         int       `json:"pages"`
	Format        string    `json:"format"`
	ExpiresAt     time.Time `json:"expires_at"`
	RemainingUses *int64    `json:"remaining_uses,omitempty"`
}

func (h *Handlers) AuthorizeLocalExport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req job.LocalAuthorizeRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	if hdr := strings.TrimSpace(r.Header.Get("Idempotency-Key")); hdr != "" {
		req.IdempotencyKey = hdr
	}
	req.IP = clientIP(r)
	req.UserAgent = r.UserAgent()
	g, token, err := h.jobs.AuthorizeLocalExport(r.Context(), req)
	if err != nil {
		writeExportError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, localGrantResponse{
		GrantID: g.ID, ReservationID: g.ReservationID, Token: token,
		Pages: g.Pages, Format: g.Format, ExpiresAt: g.ExpiresAt, RemainingUses: g.RemainingUses,
	})
}

func (h *Handlers) CompleteLocalExport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		Token string `json:"token"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	if err := h.jobs.CompleteLocalExport(r.Context(), chi.URLParam(r, "id"), req.Token); err != nil {
		writeExportError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handlers) ReleaseLocalExport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var token, reason string
	if strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1024))
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
			return
		}
		token = strings.TrimSpace(string(body))
	} else {
		var req struct {
			Token  string `json:"token"`
			Reason string `json:"reason"`
		}
		if err := httpx.Decode(r, &req); err != nil {
			httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
			return
		}
		token = req.Token
		reason = req.Reason
	}
	if err := h.jobs.ReleaseLocalExport(r.Context(), chi.URLParam(r, "id"), token, reason); err != nil {
		writeExportError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
