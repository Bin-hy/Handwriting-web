package importjob

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
)

type fakeStore struct {
	jobs   map[string]*domain.ImportJob
	byIdem map[string]*domain.ImportJob
}

func newFakeStore() *fakeStore {
	return &fakeStore{jobs: map[string]*domain.ImportJob{}, byIdem: map[string]*domain.ImportJob{}}
}

func (f *fakeStore) GetImportByIdempotency(_ context.Context, _, key string) (*domain.ImportJob, error) {
	if j, ok := f.byIdem[key]; ok {
		return j, nil
	}
	return nil, sql.ErrNoRows
}
func (f *fakeStore) CreateImportJob(_ context.Context, j *domain.ImportJob) error {
	f.jobs[j.ID] = j
	f.byIdem[j.IdempotencyKey] = j
	return nil
}
func (f *fakeStore) GetImportJob(_ context.Context, id string) (*domain.ImportJob, error) {
	if j, ok := f.jobs[id]; ok {
		return j, nil
	}
	return nil, sql.ErrNoRows
}
func (f *fakeStore) SetImportStage(_ context.Context, id, stage string, at time.Time) error {
	if j, ok := f.jobs[id]; ok {
		j.Stage = stage
		if j.Status == domain.JobQueued {
			j.Status = domain.JobRunning
		}
		j.StartedAt = &at
	}
	return nil
}
func (f *fakeStore) CompleteImport(_ context.Context, id string, pages, regions []byte, omml int, workerID string, at, expiresAt time.Time) error {
	if j, ok := f.jobs[id]; ok {
		j.Status = domain.JobSucceeded
		j.PagesJSON = pages
		j.RegionsJSON = regions
		j.OMMLCount = omml
		j.WorkerID = &workerID
		j.FinishedAt = &at
		j.ExpiresAt = &expiresAt
	}
	return nil
}
func (f *fakeStore) FailImport(_ context.Context, id, code, message string, at time.Time) error {
	if j, ok := f.jobs[id]; ok {
		j.Status = domain.JobFailed
		j.ErrorCode = &code
		j.ErrorMessage = &message
		j.FinishedAt = &at
	}
	return nil
}
func (f *fakeStore) RequeueImport(_ context.Context, id string, at time.Time) (int, error) {
	j, ok := f.jobs[id]
	if !ok {
		return 0, sql.ErrNoRows
	}
	j.Status = domain.JobQueued
	j.Attempts++
	j.QueuedAt = &at
	return j.Attempts, nil
}

type fakeObjects struct {
	puts    []string
	deleted []string
	getURL  string
	putURL  string
}

func (f *fakeObjects) Put(_ context.Context, key string, _ io.Reader, _ int64, _ string) error {
	f.puts = append(f.puts, key)
	return nil
}
func (f *fakeObjects) PresignGet(_ context.Context, key string, _ time.Duration) (string, error) {
	if f.getURL != "" {
		return f.getURL, nil
	}
	return "https://get.example/" + key, nil
}
func (f *fakeObjects) PresignPut(_ context.Context, key string, _ time.Duration) (string, error) {
	if f.putURL != "" {
		return f.putURL, nil
	}
	return "https://put.example/" + key, nil
}
func (f *fakeObjects) Delete(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	return nil
}

type fakePublisher struct {
	messages []domain.ImportJobMessage
	err      error
}

func (f *fakePublisher) Publish(_ context.Context, msg domain.ImportJobMessage) error {
	if f.err != nil {
		return f.err
	}
	f.messages = append(f.messages, msg)
	return nil
}

func newFixture() (*Service, *fakeStore, *fakeObjects, *fakePublisher) {
	st := newFakeStore()
	obj := &fakeObjects{}
	pub := &fakePublisher{}
	svc := New(st, obj, pub, "prod-1", 30<<20, 100, 24*time.Hour)
	svc.now = func() time.Time { return time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC) }
	return svc, st, obj, pub
}

func pdfBytes() []byte {
	return []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")
}

func docxBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(`<w:document xmlns:w="x"><w:body/></w:document>`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCreateImportPDF(t *testing.T) {
	svc, st, obj, pub := newFixture()
	j, err := svc.CreateImport(context.Background(), CreateImportRequest{
		Filename: "doc.pdf", IdempotencyKey: "idem-1", ExtractRegions: true, Reader: bytes.NewReader(pdfBytes()),
	})
	if err != nil {
		t.Fatal(err)
	}
	if j.Status != domain.JobQueued || j.InputKind != "pdf" || !j.ExtractRegions {
		t.Fatalf("job = %+v", j)
	}
	if len(obj.puts) != 1 || !strings.HasPrefix(obj.puts[0], "imports/prod-1/"+j.ID+"/input.pdf") {
		t.Fatalf("puts = %v", obj.puts)
	}
	if len(st.jobs) != 1 || len(pub.messages) != 1 {
		t.Fatalf("jobs=%d messages=%d", len(st.jobs), len(pub.messages))
	}
	msg := pub.messages[0]
	if msg.InputKind != "pdf" || !msg.ExtractRegions || msg.DPI != 200 || msg.MaxPages != 100 {
		t.Fatalf("message = %+v", msg)
	}
	if len(msg.PageUploadURLs) != 100 || len(msg.PageObjectKeys) != 100 {
		t.Fatalf("urls=%d keys=%d", len(msg.PageUploadURLs), len(msg.PageObjectKeys))
	}
	if msg.PageObjectKeys[0] != "imports/prod-1/"+j.ID+"/pages/0.png" {
		t.Fatalf("first key = %s", msg.PageObjectKeys[0])
	}
}

func TestCreateImportDocx(t *testing.T) {
	svc, _, _, pub := newFixture()
	j, err := svc.CreateImport(context.Background(), CreateImportRequest{
		Filename: "doc.docx", IdempotencyKey: "idem-docx", Reader: bytes.NewReader(docxBytes(t)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if j.InputKind != "docx" || pub.messages[0].InputKind != "docx" {
		t.Fatalf("kind = %s/%s", j.InputKind, pub.messages[0].InputKind)
	}
}

func TestCreateImportIdempotent(t *testing.T) {
	svc, st, obj, pub := newFixture()
	existing := &domain.ImportJob{ID: "job-existing", IdempotencyKey: "idem-1", Status: domain.JobSucceeded}
	st.jobs[existing.ID] = existing
	st.byIdem[existing.IdempotencyKey] = existing

	j, err := svc.CreateImport(context.Background(), CreateImportRequest{
		Filename: "doc.pdf", IdempotencyKey: "idem-1", Reader: bytes.NewReader(pdfBytes()),
	})
	if err != nil {
		t.Fatal(err)
	}
	if j.ID != existing.ID || len(obj.puts) != 0 || len(pub.messages) != 0 {
		t.Fatalf("idempotency not honored: %+v puts=%v messages=%d", j, obj.puts, len(pub.messages))
	}
}

func TestCreateImportRejects(t *testing.T) {
	svc, _, _, _ := newFixture()
	cases := []struct {
		name string
		req  CreateImportRequest
		want error
	}{
		{"bad ext", CreateImportRequest{Filename: "a.txt", IdempotencyKey: "k", Reader: bytes.NewReader(pdfBytes())}, ErrUnsupportedType},
		{"magic mismatch", CreateImportRequest{Filename: "a.docx", IdempotencyKey: "k", Reader: bytes.NewReader(pdfBytes())}, ErrUnsupportedType},
		{"plain zip", CreateImportRequest{Filename: "a.docx", IdempotencyKey: "k", Reader: bytes.NewReader([]byte("PK\x03\x04not-a-zip"))}, ErrUnsupportedType},
		{"empty", CreateImportRequest{Filename: "a.pdf", IdempotencyKey: "k", Reader: bytes.NewReader(nil)}, ErrInvalidFile},
	}
	for _, tc := range cases {
		if _, err := svc.CreateImport(context.Background(), tc.req); !errors.Is(err, tc.want) {
			t.Fatalf("%s: error = %v, want %v", tc.name, err, tc.want)
		}
	}

	small := New(newFakeStore(), &fakeObjects{}, &fakePublisher{}, "prod-1", 10, 100, time.Hour)
	_, err := small.CreateImport(context.Background(), CreateImportRequest{
		Filename: "a.pdf", IdempotencyKey: "k", Reader: bytes.NewReader(pdfBytes()),
	})
	if !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("size error = %v", err)
	}
}

func TestHandleResultStageAndSuccess(t *testing.T) {
	svc, st, obj, _ := newFixture()
	j, err := svc.CreateImport(context.Background(), CreateImportRequest{
		Filename: "doc.pdf", IdempotencyKey: "idem-1", Reader: bytes.NewReader(pdfBytes()),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.HandleResult(context.Background(), domain.ImportResult{
		JobID: j.ID, Event: "stage", Stage: "rasterizing",
	}); err != nil {
		t.Fatal(err)
	}
	if st.jobs[j.ID].Stage != "rasterizing" || st.jobs[j.ID].Status != domain.JobRunning {
		t.Fatalf("after stage: %+v", st.jobs[j.ID])
	}

	pages := []domain.ImportPage{{ObjectKey: "p0", Width: 1654, Height: 2339}}
	regions := json.RawMessage(`[{"x":1,"y":2}]`)
	err = svc.HandleResult(context.Background(), domain.ImportResult{
		JobID: j.ID, Status: "succeeded", WorkerID: "w-1", Pages: pages, Regions: regions, OMMLCount: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	done := st.jobs[j.ID]
	if done.Status != domain.JobSucceeded || done.OMMLCount != 3 || len(done.PagesJSON) == 0 || len(done.RegionsJSON) == 0 {
		t.Fatalf("job = %+v", done)
	}
	if len(obj.deleted) != 1 || obj.deleted[0] != j.InputObjectKey {
		t.Fatalf("deleted = %v", obj.deleted)
	}

	if err := svc.HandleResult(context.Background(), domain.ImportResult{
		JobID: j.ID, Status: "succeeded", Pages: pages,
	}); err != nil {
		t.Fatal(err)
	}
	if len(obj.deleted) != 1 {
		t.Fatalf("terminal result deleted input again: %v", obj.deleted)
	}
}

func TestHandleResultFailedDeletesInput(t *testing.T) {
	svc, st, obj, _ := newFixture()
	j, err := svc.CreateImport(context.Background(), CreateImportRequest{
		Filename: "doc.pdf", IdempotencyKey: "idem-1", Reader: bytes.NewReader(pdfBytes()),
	})
	if err != nil {
		t.Fatal(err)
	}
	err = svc.HandleResult(context.Background(), domain.ImportResult{
		JobID: j.ID, Status: "failed", ErrorCode: "CONVERT_FAILED", ErrorMessage: "soffice exit 1",
	})
	if err != nil {
		t.Fatal(err)
	}
	done := st.jobs[j.ID]
	if done.Status != domain.JobFailed || done.ErrorCode == nil || *done.ErrorCode != "CONVERT_FAILED" {
		t.Fatalf("job = %+v", done)
	}
	if len(obj.deleted) != 1 {
		t.Fatalf("deleted = %v", obj.deleted)
	}
}

func TestPageURLs(t *testing.T) {
	svc, st, _, _ := newFixture()
	j, err := svc.CreateImport(context.Background(), CreateImportRequest{
		Filename: "doc.pdf", IdempotencyKey: "idem-1", Reader: bytes.NewReader(pdfBytes()),
	})
	if err != nil {
		t.Fatal(err)
	}
	st.jobs[j.ID].PagesJSON = []byte(`[{"object_key":"a","width":1,"height":2},{"object_key":"b","width":3,"height":4}]`)
	urls, err := svc.PageURLs(context.Background(), st.jobs[j.ID])
	if err != nil {
		t.Fatal(err)
	}
	if len(urls) != 2 || urls[0].Width != 1 || !strings.HasSuffix(urls[1].URL, "/b") {
		t.Fatalf("urls = %+v", urls)
	}
}
