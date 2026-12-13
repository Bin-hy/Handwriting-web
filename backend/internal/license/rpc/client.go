package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	pb "handwriting/web/backend/gen/license/v1"
	"handwriting/web/backend/internal/license/service"
)

type Client struct {
	conn *grpc.ClientConn
	api  pb.LicenseServiceClient
}

func NewClient(addr, clientID, secret string, opts ...grpc.DialOption) (*Client, error) {
	if len(opts) == 0 {
		opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}
	opts = append(opts, grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, callOpts ...grpc.CallOption) error {
		ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+secret, "x-client-id", clientID)
		return invoker(ctx, method, req, reply, cc, callOpts...)
	}))

	conn, err := grpc.NewClient(addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("new license client: %w", err)
	}
	return &Client{conn: conn, api: pb.NewLicenseServiceClient(conn)}, nil
}

func (c *Client) Close() error {
	return c.conn.Close()
}

func (c *Client) Validate(ctx context.Context, key string, pages int) (*service.Entitlement, error) {
	resp, err := c.api.Validate(ctx, &pb.ValidateRequest{Key: key, Pages: uint32(pages)})
	if err != nil {
		return nil, MapClientError(err)
	}
	return &service.Entitlement{
		Valid:         resp.GetValid(),
		Reason:        resp.GetReason(),
		RemainingUses: resp.RemainingUses,
		ExpiresAt:     timePtr(resp.ExpiresAt),
	}, nil
}

func (c *Client) GetEntitlement(ctx context.Context, key string) (*service.Entitlement, error) {
	resp, err := c.api.GetEntitlement(ctx, &pb.GetEntitlementRequest{Key: key})
	if err != nil {
		return nil, MapClientError(err)
	}
	if resp.GetStatus() == "invalid" {
		return &service.Entitlement{Valid: false, Reason: "INVALID_KEY"}, nil
	}
	return &service.Entitlement{
		Valid:            true,
		RemainingUses:    resp.RemainingUses,
		ExpiresAt:        timePtr(resp.ExpiresAt),
		DailyExportsUsed: int(resp.GetDailyExportsUsed()),
		DailyPagesUsed:   int(resp.GetDailyPagesUsed()),
	}, nil
}

func (c *Client) Reserve(ctx context.Context, key, jobID, idempotencyKey string, pages int, ip, userAgent string) (*service.ReserveResult, error) {
	resp, err := c.api.Reserve(ctx, &pb.ReserveRequest{
		Key:            key,
		JobId:          jobID,
		IdempotencyKey: idempotencyKey,
		Pages:          uint32(pages),
		ClientIp:       ip,
		UserAgent:      userAgent,
	})
	if err != nil {
		return nil, MapClientError(err)
	}
	return &service.ReserveResult{
		ReservationID:        resp.GetReservationId(),
		KeyPrefix:            resp.GetKeyPrefix(),
		RemainingUses:        resp.RemainingUses,
		ExpiresAt:            timePtr(resp.ExpiresAt),
		ReservationExpiresAt: time.Unix(resp.GetReservationExpiresAt(), 0).UTC(),
	}, nil
}

func (c *Client) Commit(ctx context.Context, reservationID string) error {
	_, err := c.api.Commit(ctx, &pb.CommitRequest{ReservationId: reservationID})
	return MapClientError(err)
}

func (c *Client) Release(ctx context.Context, reservationID, reason string) error {
	_, err := c.api.Release(ctx, &pb.ReleaseRequest{ReservationId: reservationID, Reason: reason})
	return MapClientError(err)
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

func (c *Client) FontManifest(ctx context.Context) ([]byte, int64, error) {
	resp, err := c.api.GetFontManifest(ctx, &pb.GetFontManifestRequest{})
	if err != nil {
		return nil, 0, MapClientError(err)
	}
	fonts := make([]manifestFont, 0, len(resp.GetFonts()))
	for _, f := range resp.GetFonts() {
		item := manifestFont{
			ID: f.GetId(), Name: f.GetName(), Tags: f.GetTags(), Family: f.GetFamily(),
			FileURL: f.GetFileUrl(), PreviewURL: f.GetPreviewUrl(),
			SHA256: f.GetSha256(), Size: f.GetSize(),
		}
		item.License.Name = f.GetLicenseName()
		item.License.URL = f.GetLicenseUrl()
		item.License.SPDX = f.GetLicenseSpdx()
		fonts = append(fonts, item)
	}
	data, err := json.Marshal(fonts)
	if err != nil {
		return nil, 0, fmt.Errorf("marshal font manifest: %w", err)
	}
	return data, resp.GetVersion(), nil
}

func timePtr(v *int64) *time.Time {
	if v == nil {
		return nil
	}
	t := time.Unix(*v, 0).UTC()
	return &t
}
