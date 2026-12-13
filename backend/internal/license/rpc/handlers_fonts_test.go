package rpc

import (
	"context"
	"testing"
	"time"

	pb "handwriting/web/backend/gen/license/v1"
	"handwriting/web/backend/internal/license/domain"
)

type fakeFontManifestStore struct {
	fonts []*domain.FontAsset
}

func (f *fakeFontManifestStore) ListPublishedFonts(ctx context.Context) ([]*domain.FontAsset, error) {
	return f.fonts, nil
}

func TestGetFontManifestURLs(t *testing.T) {
	now := time.Unix(1700000000, 0)
	store := &fakeFontManifestStore{fonts: []*domain.FontAsset{
		{
			ID: "zhongqi-wujiarui", Name: "钟齐吴嘉睿", Family: "WuJiaRui",
			Tags: []string{"钢笔"}, LicenseName: "授权",
			Source: domain.FontSourceManaged, Status: domain.FontStatusPublished,
			FileName: "WuJiaRui.ttf", FileSHA256: "484976ba00000000000000000000000000000000000000000000000000000000", FileSize: 10,
			PreviewSHA256: "abcdef1200000000000000000000000000000000000000000000000000000000", UpdatedAt: now,
		},
		{
			ID: "ma-shan-zheng", Name: "马善政", Family: "Ma Shan Zheng",
			Tags: []string{"毛笔"}, LicenseName: "OFL",
			Source: domain.FontSourceBuiltin, Status: domain.FontStatusPublished,
			FileName: "MaShanZheng-Regular.ttf", FileSHA256: "1111111111111111111111111111111111111111111111111111111111111111",
			FileSize: 20, UpdatedAt: now.Add(time.Second),
		},
	}}
	s := NewServer(nil, nil, nil, store)
	ctx := context.WithValue(context.Background(), productKey, &domain.Product{ID: "p1"})
	resp, err := s.GetFontManifest(ctx, &pb.GetFontManifestRequest{ProductId: "p1"})
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if len(resp.Fonts) != 2 || resp.Version != now.Add(time.Second).Unix() {
		t.Fatalf("unexpected response: %+v", resp)
	}
	managed := resp.Fonts[0]
	if managed.FileUrl != "/fonts/zhongqi-wujiarui/WuJiaRui.ttf?v=484976ba" {
		t.Fatalf("managed file url = %q", managed.FileUrl)
	}
	if managed.PreviewUrl != "/fonts/zhongqi-wujiarui/preview.png?v=abcdef12" {
		t.Fatalf("managed preview url = %q", managed.PreviewUrl)
	}
	if managed.Builtin {
		t.Fatal("managed marked builtin")
	}
	builtin := resp.Fonts[1]
	if builtin.FileUrl != "/api/assets/files/fonts/ma-shan-zheng/MaShanZheng-Regular.ttf" ||
		builtin.PreviewUrl != "/api/assets/files/fonts/ma-shan-zheng/preview.png" || !builtin.Builtin {
		t.Fatalf("unexpected builtin: %+v", builtin)
	}
}
