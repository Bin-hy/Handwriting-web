package rpc

import (
	"context"
	"errors"
	"time"

	pb "handwriting/web/backend/gen/license/v1"
	"handwriting/web/backend/internal/license/service"
)

func (s *Server) Validate(ctx context.Context, req *pb.ValidateRequest) (*pb.ValidateResponse, error) {
	product, err := productFromContext(ctx)
	if err != nil {
		return nil, err
	}
	ent, err := s.quota.Validate(ctx, product.ID, product.KeyPrefix, req.GetKey(), int(req.GetPages()))
	if err != nil {
		if errors.Is(err, service.ErrInvalidKeyFormat) || errors.Is(err, service.ErrKeyNotFound) {
			return &pb.ValidateResponse{Valid: false, Reason: "INVALID_KEY"}, nil
		}
		return nil, mapError(err)
	}
	return &pb.ValidateResponse{
		Valid:         ent.Valid,
		Reason:        ent.Reason,
		RemainingUses: ent.RemainingUses,
		ExpiresAt:     unixPtr(ent.ExpiresAt),
	}, nil
}

func (s *Server) GetEntitlement(ctx context.Context, req *pb.GetEntitlementRequest) (*pb.GetEntitlementResponse, error) {
	product, err := productFromContext(ctx)
	if err != nil {
		return nil, err
	}
	ent, err := s.quota.GetEntitlement(ctx, product.ID, product.KeyPrefix, req.GetKey())
	if err != nil {
		if errors.Is(err, service.ErrInvalidKeyFormat) || errors.Is(err, service.ErrKeyNotFound) {
			return &pb.GetEntitlementResponse{Status: "invalid"}, nil
		}
		return nil, mapError(err)
	}
	return &pb.GetEntitlementResponse{
		Status:           string(ent.Status),
		RemainingUses:    ent.RemainingUses,
		ExpiresAt:        unixPtr(ent.ExpiresAt),
		DailyExportsUsed: int64(ent.DailyExportsUsed),
		DailyPagesUsed:   int64(ent.DailyPagesUsed),
	}, nil
}

func (s *Server) Reserve(ctx context.Context, req *pb.ReserveRequest) (*pb.ReserveResponse, error) {
	product, err := productFromContext(ctx)
	if err != nil {
		return nil, err
	}
	res, err := s.quota.Reserve(ctx, service.ReserveRequest{
		ProductID:      product.ID,
		ProductPrefix:  product.KeyPrefix,
		Key:            req.GetKey(),
		JobID:          req.GetJobId(),
		IdempotencyKey: req.GetIdempotencyKey(),
		Pages:          int(req.GetPages()),
		ClientIP:       req.GetClientIp(),
		UserAgent:      req.GetUserAgent(),
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &pb.ReserveResponse{
		ReservationId:        res.ReservationID,
		RemainingUses:        res.RemainingUses,
		ExpiresAt:            unixPtr(res.ExpiresAt),
		ReservationExpiresAt: res.ReservationExpiresAt.Unix(),
		KeyPrefix:            res.KeyPrefix,
	}, nil
}

func (s *Server) Commit(ctx context.Context, req *pb.CommitRequest) (*pb.CommitResponse, error) {
	product, err := productFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.quota.Commit(ctx, product.ID, req.GetReservationId()); err != nil {
		return nil, mapError(err)
	}
	return &pb.CommitResponse{Ok: true}, nil
}

func (s *Server) Release(ctx context.Context, req *pb.ReleaseRequest) (*pb.ReleaseResponse, error) {
	product, err := productFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.quota.Release(ctx, product.ID, req.GetReservationId(), req.GetReason()); err != nil {
		return nil, mapError(err)
	}
	return &pb.ReleaseResponse{Ok: true}, nil
}

func unixPtr(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	v := t.Unix()
	return &v
}
