package rpc

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	pb "handwriting/web/backend/gen/license/v1"
	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/license/service"
	keycrypto "handwriting/web/backend/internal/platform/crypto"
)

type fakeQuota struct {
	validateFn    func(context.Context, string, string, string, int) (*service.Entitlement, error)
	reserveFn     func(context.Context, service.ReserveRequest) (*service.ReserveResult, error)
	commitFn      func(context.Context, string, string) error
	releaseFn     func(context.Context, string, string, string) error
	lastReserve   service.ReserveRequest
	commitProduct string
}

func (f *fakeQuota) Validate(ctx context.Context, productID, prefix, key string, pages int) (*service.Entitlement, error) {
	if f.validateFn != nil {
		return f.validateFn(ctx, productID, prefix, key, pages)
	}
	return &service.Entitlement{Valid: true, Status: domain.KeyStatusActive}, nil
}

func (f *fakeQuota) GetEntitlement(ctx context.Context, productID, prefix, key string) (*service.Entitlement, error) {
	return &service.Entitlement{Valid: true, Status: domain.KeyStatusActive, DailyExportsUsed: 2, DailyPagesUsed: 20}, nil
}

func (f *fakeQuota) Reserve(ctx context.Context, req service.ReserveRequest) (*service.ReserveResult, error) {
	f.lastReserve = req
	if f.reserveFn != nil {
		return f.reserveFn(ctx, req)
	}
	remaining := int64(4)
	return &service.ReserveResult{
		ReservationID:        "res-1",
		RemainingUses:        &remaining,
		ReservationExpiresAt: time.Now().Add(30 * time.Minute).UTC(),
	}, nil
}

func (f *fakeQuota) Commit(ctx context.Context, productID, reservationID string) error {
	f.commitProduct = productID
	if f.commitFn != nil {
		return f.commitFn(ctx, productID, reservationID)
	}
	return nil
}

func (f *fakeQuota) Release(ctx context.Context, productID, reservationID, reason string) error {
	if f.releaseFn != nil {
		return f.releaseFn(ctx, productID, reservationID, reason)
	}
	return nil
}

type fakeClients struct {
	client  *domain.ServiceClient
	product *domain.Product
}

func (f *fakeClients) GetServiceClient(context.Context, string) (*domain.ServiceClient, *domain.Product, error) {
	return f.client, f.product, nil
}
func (f *fakeClients) TouchServiceClient(context.Context, string, time.Time) error { return nil }

func setupAuthServer(t *testing.T, quota *fakeQuota) (*bufconn.Listener, *fakeClients, *keycrypto.Hasher) {
	t.Helper()
	hasher := keycrypto.NewHasher("pepper")
	clients := &fakeClients{
		client: &domain.ServiceClient{
			ID: "client-1", ProductID: "prod-1", ClientID: "client-1",
			SecretHash: hasher.Hash("secret"), Status: "active",
		},
		product: &domain.Product{ID: "prod-1", Code: "handwriting", KeyPrefix: "HW", Status: "active"},
	}
	server := NewServer(quota, clients, hasher, nil)
	lis := bufconn.Listen(1024 * 1024)
	grpcServer := grpc.NewServer(grpc.UnaryInterceptor(server.UnaryAuthInterceptor))
	server.Register(grpcServer)
	go func() { _ = grpcServer.Serve(lis) }()
	t.Cleanup(grpcServer.Stop)
	return lis, clients, hasher
}

func dial(t *testing.T, lis *bufconn.Listener, clientID, secret string) *Client {
	t.Helper()
	client, err := NewClient("passthrough:///bufnet", clientID, secret,
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestAuthRequired(t *testing.T) {
	lis, _, _ := setupAuthServer(t, &fakeQuota{})
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	_, err = pb.NewLicenseServiceClient(conn).Validate(context.Background(), &pb.ValidateRequest{Key: "x"})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("code = %v, want Unauthenticated", status.Code(err))
	}
}

func TestAuthWrongSecret(t *testing.T) {
	lis, _, _ := setupAuthServer(t, &fakeQuota{})
	client := dial(t, lis, "client-1", "wrong")

	_, err := client.Validate(context.Background(), "HW-0000-0000-0000-0000", 10)
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("code = %v, want Unauthenticated", status.Code(err))
	}
}

func TestValidateAndReserve(t *testing.T) {
	fq := &fakeQuota{}
	lis, _, _ := setupAuthServer(t, fq)
	client := dial(t, lis, "client-1", "secret")

	ent, err := client.Validate(context.Background(), "HW-0000-0000-0000-0000", 10)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if !ent.Valid {
		t.Fatal("expected valid entitlement")
	}

	res, err := client.Reserve(context.Background(), "HW-0000-0000-0000-0000", "job-1", "idem-1", 10, "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if res.ReservationID != "res-1" {
		t.Fatalf("reservation = %q", res.ReservationID)
	}
	if fq.lastReserve.ProductID != "prod-1" || fq.lastReserve.ProductPrefix != "HW" {
		t.Fatalf("product not derived from auth: %+v", fq.lastReserve)
	}
}

func TestErrorMapping(t *testing.T) {
	fq := &fakeQuota{
		validateFn: func(context.Context, string, string, string, int) (*service.Entitlement, error) {
			return nil, service.ErrKeyExhausted
		},
	}
	lis, _, _ := setupAuthServer(t, fq)
	client := dial(t, lis, "client-1", "secret")

	_, err := client.Validate(context.Background(), "HW-0000-0000-0000-0000", 10)
	if !errors.Is(err, service.ErrKeyExhausted) {
		t.Fatalf("error = %v, want exhausted", err)
	}
}

func TestCommitUsesAuthenticatedProduct(t *testing.T) {
	fq := &fakeQuota{}
	lis, _, _ := setupAuthServer(t, fq)
	client := dial(t, lis, "client-1", "secret")

	if err := client.Commit(context.Background(), "res-1"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if fq.commitProduct != "prod-1" {
		t.Fatalf("commit product = %q, want prod-1", fq.commitProduct)
	}
}
