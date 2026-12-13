package domain

import "time"

type FontSource string

const (
	FontSourceBuiltin FontSource = "builtin"
	FontSourceManaged FontSource = "managed"
)

type FontStatus string

const (
	FontStatusDraft     FontStatus = "draft"
	FontStatusPublished FontStatus = "published"
	FontStatusOffline   FontStatus = "offline"
)

type FontAsset struct {
	ID            string
	Name          string
	Family        string
	Tags          []string
	LicenseName   string
	LicenseURL    string
	LicenseSPDX   string
	Source        FontSource
	Status        FontStatus
	FileKey       string
	FileName      string
	FileSHA256    string
	FileSize      int64
	PreviewKey    string
	PreviewSHA256 string
	SortOrder     int
	PublishedAt   *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (f FontAsset) IsBuiltin() bool {
	return f.Source == FontSourceBuiltin
}

func (f FontAsset) CanDelete() bool {
	return f.Source == FontSourceManaged && f.Status == FontStatusDraft
}

func (f FontAsset) CanPublish() bool {
	return f.Status != FontStatusPublished
}

func (f FontAsset) CanUnpublish() bool {
	return f.Status == FontStatusPublished
}

func (f FontAsset) CanEditFile() bool {
	return f.Source == FontSourceManaged && f.Status != FontStatusPublished
}

func (f FontAsset) FileReady() bool {
	return f.FileKey != "" && f.FileSHA256 != "" && f.FileSize > 0
}

func (f FontAsset) PreviewReady() bool {
	return f.PreviewKey != "" && f.PreviewSHA256 != ""
}

func ValidFontStatus(status FontStatus) bool {
	switch status {
	case FontStatusDraft, FontStatusPublished, FontStatusOffline:
		return true
	default:
		return false
	}
}

func ValidFontSource(source FontSource) bool {
	switch source {
	case FontSourceBuiltin, FontSourceManaged:
		return true
	default:
		return false
	}
}
