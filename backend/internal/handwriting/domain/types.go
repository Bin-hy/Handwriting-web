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
