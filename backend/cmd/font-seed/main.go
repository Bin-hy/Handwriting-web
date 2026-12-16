package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"handwriting/web/backend/internal/handwriting/assets"
	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/license/fontcat"
	"handwriting/web/backend/internal/license/store"
	"handwriting/web/backend/internal/platform/config"
	platforms3 "handwriting/web/backend/internal/platform/s3"
)

type manifest struct {
	Fonts []manifestFont `json:"fonts"`
}

type manifestFont struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Tags       []string `json:"tags"`
	FileURL    string   `json:"fileUrl"`
	PreviewURL string   `json:"previewUrl"`
	License    struct {
		Name string `json:"name"`
		URL  string `json:"url"`
		SPDX string `json:"spdx"`
	} `json:"license"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Family string `json:"family"`
}

func main() {
	dryRun := flag.Bool("dry-run", false, "print planned rows without touching MySQL or object storage")
	skipCheck := flag.Bool("skip-object-check", false, "skip HEAD verification of existing font objects")
	flag.Parse()

	ms, err := loadManifest()
	if err != nil {
		fatal("%v", err)
	}

	if *dryRun {
		for _, f := range ms.Fonts {
			source := fontSource(f)
			fileKey, previewKey, _ := fontKeys(f)
			fmt.Printf("%-20s %-8s %-28s %s\n", f.ID, source, fileKey, previewKey)
		}
		fmt.Printf("total=%d\n", len(ms.Fonts))
		return
	}

	dsn := strings.TrimSpace(os.Getenv("LICENSE_DB_DSN"))
	if dsn == "" {
		fatal("LICENSE_DB_DSN is required")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		fatal("open db: %v", err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		fatal("ping db: %v", err)
	}

	fontStorage, err := config.LoadFontStorage()
	if err != nil {
		fatal("load font storage config: %v", err)
	}
	fontStore, err := fontcat.NewS3Store(platforms3.Options{
		Endpoint:       fontStorage.S3.Endpoint,
		Region:         fontStorage.S3.Region,
		Bucket:         fontStorage.S3.Bucket,
		AccessKey:      fontStorage.S3.AccessKey,
		SecretKey:      fontStorage.S3.SecretKey,
		UseSSL:         fontStorage.S3.UseSSL,
		ForcePathStyle: fontStorage.S3.ForcePathStyle,
	}, fontStorage.PresignTTL)
	if err != nil {
		fatal("init font storage: %v", err)
	}

	st := store.New(db)
	created, skipped := 0, 0
	for i, f := range ms.Fonts {
		source := fontSource(f)
		fileKey, previewKey, fileName := fontKeys(f)

		if _, err := st.GetFont(ctx, f.ID); err == nil {
			skipped++
			fmt.Printf("skip %s (exists)\n", f.ID)
			continue
		} else if !errors.Is(err, sql.ErrNoRows) {
			fatal("get font %s: %v", f.ID, err)
		}

		if source == "managed" && !*skipCheck {
			size, err := fontStore.Head(ctx, fileKey)
			if err != nil {
				fatal("font %s object %s: %v (upload fonts first)", f.ID, fileKey, err)
			}
			if size != f.Size {
				fatal("font %s object size = %d, want %d", f.ID, size, f.Size)
			}
		}

		asset := &domain.FontAsset{
			ID:          f.ID,
			Name:        f.Name,
			Family:      f.Family,
			Tags:        f.Tags,
			LicenseName: f.License.Name,
			LicenseURL:  f.License.URL,
			LicenseSPDX: f.License.SPDX,
			Source:      domain.FontSource(source),
			Status:      domain.FontStatusPublished,
			FileName:    fileName,
			FileSHA256:  f.SHA256,
			FileSize:    f.Size,
			SortOrder:   (i + 1) * 10,
			PublishedAt: ptrTime(time.Now().UTC()),
			CreatedAt:   time.Now().UTC(),
			UpdatedAt:   time.Now().UTC(),
		}
		if source == "managed" {
			asset.FileKey = fileKey
			asset.PreviewKey = previewKey
			previewData, err := fs.ReadFile(assets.BuiltinFS(), "fonts/"+f.ID+"/preview.png")
			if err != nil {
				fatal("read embedded preview %s: %v", f.ID, err)
			}
			sum := sha256.Sum256(previewData)
			asset.PreviewSHA256 = hex.EncodeToString(sum[:])
			if err := fontStore.Put(ctx, previewKey, bytes.NewReader(previewData), int64(len(previewData)), "image/png"); err != nil {
				fatal("upload preview %s: %v", f.ID, err)
			}
		}
		if err := st.CreateFont(ctx, asset); err != nil {
			fatal("create font %s: %v", f.ID, err)
		}
		created++
		fmt.Printf("created %s (%s)\n", f.ID, source)
	}
	fmt.Printf("done: created=%d skipped=%d total=%d\n", created, skipped, len(ms.Fonts))
}

func loadManifest() (*manifest, error) {
	data, err := fs.ReadFile(assets.BuiltinFS(), "manifest.json")
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	var ms manifest
	if err := json.Unmarshal(data, &ms); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	if len(ms.Fonts) == 0 {
		return nil, fmt.Errorf("manifest has no fonts")
	}
	return &ms, nil
}

func fontSource(f manifestFont) string {
	if strings.HasPrefix(f.FileURL, "/api/") {
		return string(domain.FontSourceBuiltin)
	}
	return string(domain.FontSourceManaged)
}

func fontKeys(f manifestFont) (fileKey, previewKey, fileName string) {
	filePath := strings.SplitN(f.FileURL, "?", 2)[0]
	fileName = path.Base(filePath)
	if fontSource(f) == string(domain.FontSourceManaged) {
		fileKey = strings.TrimPrefix(filePath, "/")
		previewKey = "fonts/" + f.ID + "/preview.png"
	}
	return fileKey, previewKey, fileName
}

func ptrTime(t time.Time) *time.Time {
	return &t
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
