package domain

import (
	"encoding/json"
	"time"
)

type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobRendering JobStatus = "rendering"
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobFailed    JobStatus = "failed"
	JobCanceled  JobStatus = "canceled"
	JobExpired   JobStatus = "expired"
)

type ExportJob struct {
	ID             string
	ProductID      string
	ReservationID  string
	KeyPrefix      string
	IdempotencyKey string
	Status         JobStatus
	Pages          int
	Format         string
	InputJSON      []byte
	ErrorCode      *string
	ErrorMessage   *string
	PDFObjectKey   *string
	PDFSizeBytes   *int64
	WorkerID       *string
	Attempts       int
	CreatedAt      time.Time
	QueuedAt       *time.Time
	StartedAt      *time.Time
	FinishedAt     *time.Time
	ExpiresAt      *time.Time
}

type JobEvent struct {
	ID        int64
	JobID     string
	Status    string
	Message   string
	CreatedAt time.Time
}

type Asset struct {
	ID        string
	ProductID string
	Kind      string
	ObjectKey string
	SHA256    []byte
	SizeBytes int64
	Mime      string
	CreatedAt time.Time
	ExpiresAt time.Time
}

type RenderAsset struct {
	Kind      string `json:"kind"`
	ObjectKey string `json:"object_key"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	URI       string `json:"uri,omitempty"`
}

type RenderJobMessage struct {
	JobID        string          `json:"job_id"`
	ProductID    string          `json:"product_id"`
	Seed         uint64          `json:"seed"`
	Pages        int             `json:"pages"`
	Format       string          `json:"format,omitempty"`
	ParamsFormat string          `json:"params_format,omitempty"`
	Attempt      int             `json:"attempt"`
	Assets       []RenderAsset   `json:"assets"`
	Params       json.RawMessage `json:"params"`
	PDFObjectKey string          `json:"pdf_object_key"`
	PDFUploadURL string          `json:"pdf_upload_url"`
}

type ImportJob struct {
	ID             string
	ProductID      string
	IdempotencyKey string
	Status         JobStatus
	Stage          string
	InputObjectKey string
	InputKind      string
	ExtractRegions bool
	PagesCount     int
	PagesJSON      []byte
	RegionsJSON    []byte
	OMMLCount      int
	ErrorCode      *string
	ErrorMessage   *string
	WorkerID       *string
	Attempts       int
	CreatedAt      time.Time
	QueuedAt       *time.Time
	StartedAt      *time.Time
	FinishedAt     *time.Time
	ExpiresAt      *time.Time
}

type ImportPage struct {
	ObjectKey string `json:"object_key"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

type ImportJobMessage struct {
	JobID          string   `json:"job_id"`
	ProductID      string   `json:"product_id"`
	Attempt        int      `json:"attempt"`
	InputURL       string   `json:"input_url"`
	InputKind      string   `json:"input_kind"`
	ExtractRegions bool     `json:"extract_regions"`
	DPI            int      `json:"dpi"`
	MaxPages       int      `json:"max_pages"`
	PageUploadURLs []string `json:"page_upload_urls"`
	PageObjectKeys []string `json:"page_object_keys"`
}

type ImportResult struct {
	JobID        string          `json:"job_id"`
	Event        string          `json:"event,omitempty"`
	Stage        string          `json:"stage,omitempty"`
	Status       string          `json:"status,omitempty"`
	WorkerID     string          `json:"worker_id,omitempty"`
	Pages        []ImportPage    `json:"pages,omitempty"`
	Regions      json.RawMessage `json:"regions,omitempty"`
	OMMLCount    int             `json:"omml_count,omitempty"`
	ErrorCode    string          `json:"error_code,omitempty"`
	ErrorMessage string          `json:"error_message,omitempty"`
}

type RenderResult struct {
	JobID        string `json:"job_id"`
	Status       string `json:"status"`
	PDFObjectKey string `json:"pdf_object_key"`
	PDFSizeBytes int64  `json:"pdf_size_bytes"`
	WorkerID     string `json:"worker_id"`
	ElapsedMS    int64  `json:"elapsed_ms"`
	ErrorCode    string `json:"error_code"`
	ErrorMessage string `json:"error_message"`
}
