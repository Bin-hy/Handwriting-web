package rpc

import (
	"context"
	"crypto/hmac"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pb "handwriting/web/backend/gen/license/v1"
	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/platform/crypto"
)

type ctxKey int

const (
	productKey ctxKey = iota
	clientKey
)

type Server struct {
	pb.UnimplementedLicenseServiceServer

	quota   Quota
	clients ClientStore
	hasher  *crypto.Hasher
	fonts   FontManifestStore
}

func NewServer(quota Quota, clients ClientStore, hasher *crypto.Hasher, fonts FontManifestStore) *Server {
	return &Server{quota: quota, clients: clients, hasher: hasher, fonts: fonts}
}

func (s *Server) Register(g *grpc.Server) {
	pb.RegisterLicenseServiceServer(g, s)
}

func (s *Server) UnaryAuthInterceptor(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing metadata")
	}
	auth := first(md.Get("authorization"))
	if !strings.HasPrefix(auth, "Bearer ") {
		return nil, status.Error(codes.Unauthenticated, "missing bearer token")
	}
	secret := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	clientID := first(md.Get("x-client-id"))
	if secret == "" || clientID == "" {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}

	client, product, err := s.clients.GetServiceClient(ctx, clientID)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid client")
	}
	if !hmac.Equal(client.SecretHash, s.hasher.Hash(secret)) {
		return nil, status.Error(codes.Unauthenticated, "invalid client secret")
	}
	if client.Status != "active" || product.Status != "active" {
		return nil, status.Error(codes.PermissionDenied, "client or product disabled")
	}

	go func() {
		touchCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.clients.TouchServiceClient(touchCtx, client.ID, time.Now().UTC())
	}()

	ctx = context.WithValue(ctx, clientKey, client)
	ctx = context.WithValue(ctx, productKey, product)
	return handler(ctx, req)
}

func productFromContext(ctx context.Context) (*domain.Product, error) {
	p, ok := ctx.Value(productKey).(*domain.Product)
	if !ok || p == nil {
		return nil, status.Error(codes.Unauthenticated, "missing product context")
	}
	return p, nil
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
