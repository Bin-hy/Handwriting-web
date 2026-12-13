package rpc

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "handwriting/web/backend/gen/license/v1"
	"handwriting/web/backend/internal/license/domain"
)

func (s *Server) GetFontManifest(ctx context.Context, _ *pb.GetFontManifestRequest) (*pb.GetFontManifestResponse, error) {
	if _, err := productFromContext(ctx); err != nil {
		return nil, err
	}
	if s.fonts == nil {
		return nil, status.Error(codes.Internal, "font store is not configured")
	}
	fonts, err := s.fonts.ListPublishedFonts(ctx)
	if err != nil {
		return nil, status.Error(codes.Internal, "list published fonts failed")
	}
	out := make([]*pb.FontAsset, 0, len(fonts))
	var version int64
	for _, f := range fonts {
		out = append(out, &pb.FontAsset{
			Id:          f.ID,
			Name:        f.Name,
			Tags:        f.Tags,
			Family:      f.Family,
			FileUrl:     publicFontURL(f, false),
			PreviewUrl:  publicFontURL(f, true),
			Sha256:      f.FileSHA256,
			Size:        f.FileSize,
			LicenseName: f.LicenseName,
			LicenseUrl:  f.LicenseURL,
			LicenseSpdx: f.LicenseSPDX,
			Builtin:     f.IsBuiltin(),
		})
		if f.UpdatedAt.Unix() > version {
			version = f.UpdatedAt.Unix()
		}
	}
	return &pb.GetFontManifestResponse{Fonts: out, Version: version}, nil
}

func publicFontURL(f *domain.FontAsset, preview bool) string {
	if f.IsBuiltin() {
		base := "/api/assets/files/fonts/" + f.ID + "/"
		if preview {
			return base + "preview.png"
		}
		return base + f.FileName
	}
	name, sha := f.FileName, f.FileSHA256
	if preview {
		name, sha = "preview.png", f.PreviewSHA256
	}
	u := "/fonts/" + f.ID + "/" + name
	if len(sha) >= 8 {
		u += "?v=" + sha[:8]
	}
	return u
}
