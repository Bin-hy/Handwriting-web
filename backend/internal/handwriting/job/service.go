package job

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
	licensesvc "handwriting/web/backend/internal/license/service"
	"handwriting/web/backend/internal/platform/id"
)

type Store interface {
	LocalGrantStore
	GetJobByIdempotency(ctx context.Context, productID, idempotencyKey string) (*domain.ExportJob, error)
	CreateJob(ctx context.Context, j *domain.ExportJob) error
	GetJob(ctx context.Context, id string) (*domain.ExportJob, error)
	MarkRendering(ctx context.Context, id, workerID string, at time.Time) error
	CompleteJob(ctx context.Context, id, pdfKey string, size int64, workerID string, at time.Time) error
	FailJob(ctx context.Context, id, code, message string, at time.Time) error
	RequeueJob(ctx context.Context, id string, at time.Time) (int, error)
	AppendEvent(ctx context.Context, jobID, status, message string, at time.Time) error
}

type AssetStore interface {
	GetAssetsByIDs(ctx context.Context, productID string, ids []string) ([]*domain.Asset, error)
}

type License interface {
	Reserve(ctx context.Context, key, jobID, idempotencyKey string, pages int, ip, userAgent string) (*licensesvc.ReserveResult, error)
	Commit(ctx context.Context, reservationID string) error
	Release(ctx context.Context, reservationID, reason string) error
	Validate(ctx context.Context, key string, pages int) (*licensesvc.Entitlement, error)
}

type Publisher interface {
	Publish(ctx context.Context, msg domain.RenderJobMessage) error
}

type Objects interface {
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
	PresignPut(ctx context.Context, key string, ttl time.Duration) (string, error)
	Delete(ctx context.Context, key string) error
}

type Service struct {
	store       Store
	assets      AssetStore
	license     License
	publisher   Publisher
	objects     Objects
	productID   string
	maxPages    int
	pdfTTL      time.Duration
	tokenSecret string
	now         func() time.Time
}

var (
	ErrNotReady         = errors.New("job is not ready")
	ErrAssetsNotFound   = errors.New("some assets were not found")
	ErrInvalidFormat    = errors.New("format must be pdf or png_zip")
	ErrInvalidParamsFmt = errors.New("params_format must be ui or handwriting")
)

func New(st Store, assets AssetStore, license License, publisher Publisher, objects Objects, productID string, maxPages int, pdfTTL time.Duration, tokenSecret string) *Service {
	return &Service{
		store: st, assets: assets, license: license, publisher: publisher, objects: objects,
		productID: productID, maxPages: maxPages, pdfTTL: pdfTTL, tokenSecret: tokenSecret,
		now: func() time.Time { return time.Now().UTC() },
	}
}

type AssetBinding struct {
	AssetID string `json:"asset_id"`
	URI     string `json:"uri"`
}

type CreateExportRequest struct {
	Key             string          `json:"key"`
	IdempotencyKey  string          `json:"idempotency_key"`
	Pages           int             `json:"pages"`
	Seed            uint64          `json:"seed"`
	Format          string          `json:"format"`
	ParamsFormat    string          `json:"params_format"`
	Params          json.RawMessage `json:"params"`
	Assets          []AssetBinding  `json:"assets"`
	AssetIDs        []string        `json:"asset_ids"`
	LocalGrantID    string          `json:"local_grant_id"`
	LocalGrantToken string          `json:"local_grant_token"`
	IP              string          `json:"-"`
	UserAgent       string          `json:"-"`
}

type jobInput struct {
	Params       json.RawMessage      `json:"params"`
	Seed         uint64               `json:"seed"`
	Format       string               `json:"format"`
	ParamsFormat string               `json:"params_format"`
	Assets       []domain.RenderAsset `json:"assets"`
}

func (s *Service) CreateExport(ctx context.Context, req CreateExportRequest) (*domain.ExportJob, error) {
	if req.Key == "" || req.IdempotencyKey == "" {
		return nil, fmt.Errorf("key and idempotency_key are required")
	}
	if req.Pages <= 0 || req.Pages > s.maxPages {
		return nil, fmt.Errorf("%w: pages must be between 1 and %d", licensesvc.ErrInvalidPages, s.maxPages)
	}
	if len(req.Params) == 0 || !json.Valid(req.Params) {
		return nil, fmt.Errorf("params must be valid JSON")
	}
	format := req.Format
	if format == "" {
		format = "pdf"
	}
	if format != "pdf" && format != "png_zip" {
		return nil, ErrInvalidFormat
	}
	paramsFormat := req.ParamsFormat
	if paramsFormat == "" {
		paramsFormat = "handwriting"
	}
	if paramsFormat != "ui" && paramsFormat != "handwriting" {
		return nil, ErrInvalidParamsFmt
	}

	existing, err := s.store.GetJobByIdempotency(ctx, s.productID, req.IdempotencyKey)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("find existing job: %w", err)
	}

	now := s.now()
	var localGrant *domain.LocalExportGrant
	var jobID, reservationID, keyPrefix string
	if req.LocalGrantID != "" || req.LocalGrantToken != "" {
		if req.LocalGrantID == "" {
			return nil, ErrGrantNotFound
		}
		if req.LocalGrantToken == "" {
			return nil, ErrGrantTokenInvalid
		}
		g, err := s.store.GetLocalGrantByID(ctx, s.productID, req.LocalGrantID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrGrantNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("get local grant: %w", err)
		}
		if !verifyLocalGrantToken(g, req.LocalGrantToken) {
			return nil, ErrGrantTokenInvalid
		}
		if g.KeyHash != hashKey(req.Key) || g.Pages != req.Pages || g.Format != format || g.IdempotencyKey != req.IdempotencyKey {
			return nil, ErrGrantConflict
		}
		if g.Status != domain.LocalGrantAuthorized && g.Status != domain.LocalGrantFallback {
			return nil, ErrGrantConflict
		}
		if !now.Before(g.ExpiresAt) {
			return nil, ErrGrantExpired
		}
		localGrant = g
		jobID = g.JobID
		reservationID = g.ReservationID
		keyPrefix = g.KeyPrefix
	}

	lookupIDs := make([]string, 0, len(req.Assets)+len(req.AssetIDs))
	for _, b := range req.Assets {
		lookupIDs = append(lookupIDs, b.AssetID)
	}
	lookupIDs = append(lookupIDs, req.AssetIDs...)
	assets, err := s.assets.GetAssetsByIDs(ctx, s.productID, uniqueStrings(lookupIDs))
	if err != nil {
		return nil, fmt.Errorf("load assets: %w", err)
	}
	byID := make(map[string]*domain.Asset, len(assets))
	for _, a := range assets {
		byID[a.ID] = a
	}
	renderAssets := make([]domain.RenderAsset, 0, len(req.Assets)+len(req.AssetIDs))
	bound := make(map[string]struct{}, len(req.Assets))
	for _, b := range req.Assets {
		if b.AssetID == "" || b.URI == "" {
			return nil, ErrAssetsNotFound
		}
		a, ok := byID[b.AssetID]
		if !ok {
			return nil, ErrAssetsNotFound
		}
		url, err := s.objects.PresignGet(ctx, a.ObjectKey, 2*time.Hour)
		if err != nil {
			return nil, fmt.Errorf("presign asset: %w", err)
		}
		renderAssets = append(renderAssets, domain.RenderAsset{
			Kind: a.Kind, ObjectKey: a.ObjectKey, URL: url, SHA256: hex.EncodeToString(a.SHA256), URI: b.URI,
		})
		bound[b.AssetID] = struct{}{}
	}
	for _, id := range uniqueStrings(req.AssetIDs) {
		if _, ok := bound[id]; ok {
			continue
		}
		a, ok := byID[id]
		if !ok {
			return nil, ErrAssetsNotFound
		}
		url, err := s.objects.PresignGet(ctx, a.ObjectKey, 2*time.Hour)
		if err != nil {
			return nil, fmt.Errorf("presign asset: %w", err)
		}
		renderAssets = append(renderAssets, domain.RenderAsset{
			Kind: a.Kind, ObjectKey: a.ObjectKey, URL: url, SHA256: hex.EncodeToString(a.SHA256),
		})
	}

	releaseReservation := func(reason string) {
		_ = s.license.Release(ctx, reservationID, reason)
		if localGrant != nil {
			_ = s.store.UpdateLocalGrantStatus(ctx, s.productID, localGrant.ID, domain.LocalGrantReleased, s.now())
		}
	}
	if localGrant == nil {
		jobID = id.New()
		reservation, err := s.license.Reserve(ctx, req.Key, jobID, req.IdempotencyKey, req.Pages, req.IP, req.UserAgent)
		if err != nil {
			return nil, err
		}
		reservationID = reservation.ReservationID
		keyPrefix = reservation.KeyPrefix
	}

	objectKey := objectKeyFor(s.productID, now, jobID, format)
	uploadURL, err := s.objects.PresignPut(ctx, objectKey, 2*time.Hour)
	if err != nil {
		releaseReservation("presign upload failed")
		return nil, fmt.Errorf("presign upload: %w", err)
	}

	input, err := json.Marshal(jobInput{
		Params: req.Params, Seed: req.Seed, Format: format, ParamsFormat: paramsFormat, Assets: renderAssets,
	})
	if err != nil {
		releaseReservation("marshal job input failed")
		return nil, err
	}
	j := &domain.ExportJob{
		ID: jobID, ProductID: s.productID, ReservationID: reservationID,
		KeyPrefix: keyPrefix, IdempotencyKey: req.IdempotencyKey,
		Status: domain.JobQueued, Pages: req.Pages, Format: format, InputJSON: input,
		CreatedAt: now, QueuedAt: &now,
	}
	expires := now.Add(s.pdfTTL)
	j.ExpiresAt = &expires
	if err := s.store.CreateJob(ctx, j); err != nil {
		releaseReservation("create job failed")
		return nil, fmt.Errorf("create job: %w", err)
	}

	msg := domain.RenderJobMessage{
		JobID: jobID, ProductID: s.productID, Seed: req.Seed, Pages: req.Pages,
		Format: format, ParamsFormat: paramsFormat,
		Attempt: 0, Assets: renderAssets, Params: req.Params,
		PDFObjectKey: objectKey, PDFUploadURL: uploadURL,
	}
	if err := s.publisher.Publish(ctx, msg); err != nil {
		_ = s.store.FailJob(ctx, jobID, "ENQUEUE_FAILED", "enqueue render job failed", s.now())
		releaseReservation("enqueue failed")
		return nil, fmt.Errorf("enqueue render job: %w", err)
	}
	if localGrant != nil {
		if err := s.store.UpdateLocalGrantStatus(ctx, s.productID, localGrant.ID, domain.LocalGrantFallback, now); err != nil {
			_ = s.store.FailJob(ctx, jobID, "GRANT_UPDATE_FAILED", "mark local grant fallback failed", s.now())
			releaseReservation("mark fallback failed")
			return nil, fmt.Errorf("mark local grant fallback: %w", err)
		}
	}
	_ = s.store.AppendEvent(ctx, jobID, string(domain.JobQueued), "job queued", now)
	return j, nil
}

func (s *Service) GetJob(ctx context.Context, jobID string) (*domain.ExportJob, error) {
	return s.store.GetJob(ctx, jobID)
}

func (s *Service) DownloadURL(ctx context.Context, jobID string) (string, error) {
	j, err := s.store.GetJob(ctx, jobID)
	if err != nil {
		return "", err
	}
	if j.Status != domain.JobSucceeded || j.PDFObjectKey == nil {
		return "", ErrNotReady
	}
	return s.objects.PresignGet(ctx, *j.PDFObjectKey, 15*time.Minute)
}

func (s *Service) Validate(ctx context.Context, key string, pages int) (*licensesvc.Entitlement, error) {
	return s.license.Validate(ctx, key, pages)
}

func (s *Service) HandleResult(ctx context.Context, result domain.RenderResult) error {
	j, err := s.store.GetJob(ctx, result.JobID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if j.Status == domain.JobSucceeded || j.Status == domain.JobFailed || j.Status == domain.JobCanceled || j.Status == domain.JobExpired {
		return nil
	}
	now := s.now()

	switch result.Status {
	case "rendering":
		_ = s.store.MarkRendering(ctx, j.ID, result.WorkerID, now)
		_ = s.store.AppendEvent(ctx, j.ID, string(domain.JobRendering), "rendering", now)
		return nil
	case "succeeded":
		if result.PDFObjectKey == "" {
			return errors.New("succeeded result missing pdf_object_key")
		}
		if err := s.license.Commit(ctx, j.ReservationID); err != nil {
			if errors.Is(err, licensesvc.ErrReservationReleased) {
				_ = s.objects.Delete(ctx, result.PDFObjectKey)
				_ = s.store.FailJob(ctx, j.ID, "RESERVATION_RELEASED", "reservation released before commit", now)
				_ = s.store.AppendEvent(ctx, j.ID, string(domain.JobFailed), "reservation released", now)
				return nil
			}
			return fmt.Errorf("commit license: %w", err)
		}
		if err := s.store.CompleteJob(ctx, j.ID, result.PDFObjectKey, result.PDFSizeBytes, result.WorkerID, now); err != nil {
			return err
		}
		_ = s.store.AppendEvent(ctx, j.ID, string(domain.JobSucceeded), "pdf generated", now)
		return nil
	case "failed":
		if j.Attempts < 3 {
			attempts, err := s.store.RequeueJob(ctx, j.ID, now)
			if err != nil {
				_ = s.license.Release(ctx, j.ReservationID, "requeue failed")
				return err
			}
			msg, err := s.buildMessage(ctx, j, attempts)
			if err != nil {
				_ = s.store.FailJob(ctx, j.ID, "REQUEUE_FAILED", err.Error(), now)
				_ = s.license.Release(ctx, j.ReservationID, "requeue input invalid")
				return nil
			}
			if err := s.publisher.Publish(ctx, *msg); err != nil {
				_ = s.store.FailJob(ctx, j.ID, "REQUEUE_FAILED", "publish retry failed", now)
				_ = s.license.Release(ctx, j.ReservationID, "requeue publish failed")
				return nil
			}
			_ = s.store.AppendEvent(ctx, j.ID, string(domain.JobQueued), "retry queued", now)
			return nil
		}
		_ = s.license.Release(ctx, j.ReservationID, "render failed")
		code := result.ErrorCode
		if code == "" {
			code = "RENDER_FAILED"
		}
		message := result.ErrorMessage
		if message == "" {
			message = "render failed"
		}
		_ = s.store.FailJob(ctx, j.ID, code, message, now)
		_ = s.store.AppendEvent(ctx, j.ID, string(domain.JobFailed), message, now)
		return nil
	default:
		return fmt.Errorf("unknown render status %q", result.Status)
	}
}

func (s *Service) buildMessage(ctx context.Context, j *domain.ExportJob, attempt int) (*domain.RenderJobMessage, error) {
	var input jobInput
	if err := json.Unmarshal(j.InputJSON, &input); err != nil {
		return nil, fmt.Errorf("parse job input: %w", err)
	}
	assets := make([]domain.RenderAsset, 0, len(input.Assets))
	for _, a := range input.Assets {
		url, err := s.objects.PresignGet(ctx, a.ObjectKey, 2*time.Hour)
		if err != nil {
			return nil, fmt.Errorf("presign asset: %w", err)
		}
		a.URL = url
		assets = append(assets, a)
	}
	key := objectKeyFor(j.ProductID, j.CreatedAt, j.ID, exportFormat(j, input.Format))
	uploadURL, err := s.objects.PresignPut(ctx, key, 2*time.Hour)
	if err != nil {
		return nil, fmt.Errorf("presign upload: %w", err)
	}
	paramsFormat := input.ParamsFormat
	if paramsFormat == "" {
		paramsFormat = "handwriting"
	}
	return &domain.RenderJobMessage{
		JobID: j.ID, ProductID: j.ProductID, Seed: input.Seed, Pages: j.Pages,
		Format: exportFormat(j, input.Format), ParamsFormat: paramsFormat,
		Attempt: attempt, Assets: assets, Params: input.Params,
		PDFObjectKey: key, PDFUploadURL: uploadURL,
	}, nil
}

func exportFormat(j *domain.ExportJob, inputFormat string) string {
	if j.Format != "" {
		return j.Format
	}
	if inputFormat != "" {
		return inputFormat
	}
	return "pdf"
}

func objectKeyFor(productID string, at time.Time, jobID, format string) string {
	ext := "pdf"
	if format == "png_zip" {
		ext = "zip"
	}
	return fmt.Sprintf("exports/%s/%s/%s.%s", productID, at.Format("2006/01"), jobID, ext)
}

func uniqueStrings(in []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
