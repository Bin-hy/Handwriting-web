package importjob

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
	"handwriting/web/backend/internal/platform/id"
)

var (
	ErrInvalidFile     = errors.New("file is empty or unreadable")
	ErrUnsupportedType = errors.New("only PDF and DOCX are supported")
	ErrFileTooLarge    = errors.New("file exceeds size limit")
)

type Store interface {
	GetImportByIdempotency(ctx context.Context, productID, idempotencyKey string) (*domain.ImportJob, error)
	CreateImportJob(ctx context.Context, j *domain.ImportJob) error
	GetImportJob(ctx context.Context, id string) (*domain.ImportJob, error)
	SetImportStage(ctx context.Context, id, stage string, at time.Time) error
	CompleteImport(ctx context.Context, id string, pages, regions []byte, omml int, workerID string, at, expiresAt time.Time) error
	FailImport(ctx context.Context, id, code, message string, at time.Time) error
	RequeueImport(ctx context.Context, id string, at time.Time) (int, error)
}

type Objects interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
	PresignPut(ctx context.Context, key string, ttl time.Duration) (string, error)
	Delete(ctx context.Context, key string) error
}

type Publisher interface {
	Publish(ctx context.Context, msg domain.ImportJobMessage) error
}

type Service struct {
	store     Store
	objects   Objects
	publisher Publisher
	productID string
	maxBytes  int
	maxPages  int
	pageTTL   time.Duration
	now       func() time.Time
}

func New(st Store, objects Objects, publisher Publisher, productID string, maxBytes, maxPages int, pageTTL time.Duration) *Service {
	return &Service{
		store: st, objects: objects, publisher: publisher, productID: productID,
		maxBytes: maxBytes, maxPages: maxPages, pageTTL: pageTTL,
		now: func() time.Time { return time.Now().UTC() },
	}
}

type CreateImportRequest struct {
	Filename       string
	IdempotencyKey string
	ExtractRegions bool
	Reader         io.Reader
}

type PageURL struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (s *Service) CreateImport(ctx context.Context, req CreateImportRequest) (*domain.ImportJob, error) {
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		return nil, errors.New("idempotency key is required")
	}
	existing, err := s.store.GetImportByIdempotency(ctx, s.productID, req.IdempotencyKey)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("find existing import: %w", err)
	}

	ext := strings.ToLower(path.Ext(strings.TrimSpace(req.Filename)))
	if ext != ".pdf" && ext != ".docx" {
		return nil, ErrUnsupportedType
	}
	data, err := io.ReadAll(io.LimitReader(req.Reader, int64(s.maxBytes)+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidFile, err)
	}
	if len(data) == 0 {
		return nil, ErrInvalidFile
	}
	if len(data) > s.maxBytes {
		return nil, ErrFileTooLarge
	}
	kind := detectKind(data)
	if kind == "" || "."+kind != ext {
		return nil, ErrUnsupportedType
	}

	now := s.now()
	jobID := id.New()
	inputKey := fmt.Sprintf("imports/%s/%s/input.%s", s.productID, jobID, kind)
	if err := s.objects.Put(ctx, inputKey, bytes.NewReader(data), int64(len(data)), contentType(kind)); err != nil {
		return nil, fmt.Errorf("store input: %w", err)
	}

	j := &domain.ImportJob{
		ID: jobID, ProductID: s.productID, IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
		Status: domain.JobQueued, InputObjectKey: inputKey, InputKind: kind,
		ExtractRegions: req.ExtractRegions, CreatedAt: now, QueuedAt: &now,
	}
	if err := s.store.CreateImportJob(ctx, j); err != nil {
		_ = s.objects.Delete(ctx, inputKey)
		return nil, fmt.Errorf("create import job: %w", err)
	}

	msg, err := s.buildMessage(ctx, j, 0)
	if err != nil {
		_ = s.store.FailImport(ctx, jobID, "ENQUEUE_FAILED", "presign import urls failed", s.now())
		_ = s.objects.Delete(ctx, inputKey)
		return nil, err
	}
	if err := s.publisher.Publish(ctx, *msg); err != nil {
		_ = s.store.FailImport(ctx, jobID, "ENQUEUE_FAILED", "enqueue import job failed", s.now())
		_ = s.objects.Delete(ctx, inputKey)
		return nil, fmt.Errorf("enqueue import job: %w", err)
	}
	return j, nil
}

func (s *Service) GetImport(ctx context.Context, id string) (*domain.ImportJob, error) {
	return s.store.GetImportJob(ctx, id)
}

// RequeueImport re-publishes a stuck job after incrementing its attempt counter.
// Callers mark the job failed when this returns an error.
func (s *Service) RequeueImport(ctx context.Context, id string) (int, error) {
	j, err := s.store.GetImportJob(ctx, id)
	if err != nil {
		return 0, err
	}
	if isTerminal(j.Status) {
		return j.Attempts, nil
	}
	attempts, err := s.store.RequeueImport(ctx, id, s.now())
	if err != nil {
		return 0, err
	}
	j.Status = domain.JobQueued
	j.Attempts = attempts
	msg, err := s.buildMessage(ctx, j, attempts)
	if err != nil {
		_ = s.store.FailImport(ctx, id, "REQUEUE_FAILED", "presign import urls failed", s.now())
		_ = s.objects.Delete(ctx, j.InputObjectKey)
		return attempts, err
	}
	if err := s.publisher.Publish(ctx, *msg); err != nil {
		_ = s.store.FailImport(ctx, id, "REQUEUE_FAILED", "publish import job failed", s.now())
		_ = s.objects.Delete(ctx, j.InputObjectKey)
		return attempts, err
	}
	return attempts, nil
}

func (s *Service) PageURLs(ctx context.Context, j *domain.ImportJob) ([]PageURL, error) {
	if len(j.PagesJSON) == 0 {
		return nil, nil
	}
	var pages []domain.ImportPage
	if err := json.Unmarshal(j.PagesJSON, &pages); err != nil {
		return nil, fmt.Errorf("parse import pages: %w", err)
	}
	out := make([]PageURL, 0, len(pages))
	for _, p := range pages {
		url, err := s.objects.PresignGet(ctx, p.ObjectKey, 2*time.Hour)
		if err != nil {
			return nil, fmt.Errorf("presign page: %w", err)
		}
		out = append(out, PageURL{URL: url, Width: p.Width, Height: p.Height})
	}
	return out, nil
}

func (s *Service) HandleResult(ctx context.Context, result domain.ImportResult) error {
	j, err := s.store.GetImportJob(ctx, result.JobID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if isTerminal(j.Status) {
		return nil
	}
	now := s.now()

	if result.Event == "stage" {
		switch result.Stage {
		case "converting", "rasterizing", "extracting":
			return s.store.SetImportStage(ctx, j.ID, result.Stage, now)
		default:
			return nil
		}
	}

	switch result.Status {
	case "succeeded":
		if len(result.Pages) == 0 {
			return errors.New("succeeded import result missing pages")
		}
		pages, err := json.Marshal(result.Pages)
		if err != nil {
			return err
		}
		regions := []byte(result.Regions)
		if len(regions) > 0 && !json.Valid(regions) {
			regions = nil
		}
		if err := s.store.CompleteImport(ctx, j.ID, pages, regions, result.OMMLCount,
			result.WorkerID, now, now.Add(s.pageTTL)); err != nil {
			return err
		}
		_ = s.objects.Delete(ctx, j.InputObjectKey)
		return nil
	case "failed":
		code := clampCode(result.ErrorCode)
		message := clampMessage(result.ErrorMessage)
		if err := s.store.FailImport(ctx, j.ID, code, message, now); err != nil {
			return err
		}
		_ = s.objects.Delete(ctx, j.InputObjectKey)
		return nil
	default:
		return fmt.Errorf("unknown import status %q", result.Status)
	}
}

func (s *Service) buildMessage(ctx context.Context, j *domain.ImportJob, attempt int) (*domain.ImportJobMessage, error) {
	inputURL, err := s.objects.PresignGet(ctx, j.InputObjectKey, 2*time.Hour)
	if err != nil {
		return nil, fmt.Errorf("presign input: %w", err)
	}
	urls := make([]string, 0, s.maxPages)
	keys := make([]string, 0, s.maxPages)
	for i := 0; i < s.maxPages; i++ {
		key := fmt.Sprintf("imports/%s/%s/pages/%d.png", s.productID, j.ID, i)
		url, err := s.objects.PresignPut(ctx, key, 2*time.Hour)
		if err != nil {
			return nil, fmt.Errorf("presign page %d: %w", i, err)
		}
		urls = append(urls, url)
		keys = append(keys, key)
	}
	return &domain.ImportJobMessage{
		JobID: j.ID, ProductID: j.ProductID, Attempt: attempt,
		InputURL: inputURL, InputKind: j.InputKind, ExtractRegions: j.ExtractRegions,
		DPI: 200, MaxPages: s.maxPages, PageUploadURLs: urls, PageObjectKeys: keys,
	}, nil
}

func detectKind(data []byte) string {
	if len(data) >= 5 && string(data[:5]) == "%PDF-" {
		return "pdf"
	}
	if len(data) >= 4 && bytes.Equal(data[:4], []byte("PK\x03\x04")) {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return ""
		}
		for _, f := range zr.File {
			if f.Name == "word/document.xml" {
				return "docx"
			}
		}
	}
	return ""
}

func contentType(kind string) string {
	if kind == "pdf" {
		return "application/pdf"
	}
	return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
}

func isTerminal(status domain.JobStatus) bool {
	return status == domain.JobSucceeded || status == domain.JobFailed || status == domain.JobCanceled || status == domain.JobExpired
}

func clampCode(code string) string {
	if code == "" {
		return "CONVERT_FAILED"
	}
	if len(code) > 32 {
		return code[:32]
	}
	return code
}

func clampMessage(message string) string {
	if message == "" {
		return "document import failed"
	}
	if len(message) > 255 {
		return message[:255]
	}
	return message
}
