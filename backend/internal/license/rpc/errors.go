package rpc

import (
	"errors"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"handwriting/web/backend/internal/license/service"
)

func mapError(err error) error {
	code := codes.Internal
	reason := "INTERNAL"
	message := "internal error"

	switch {
	case errors.Is(err, service.ErrInvalidKeyFormat):
		code, reason, message = codes.InvalidArgument, "INVALID_KEY", "invalid key"
	case errors.Is(err, service.ErrKeyNotFound):
		code, reason, message = codes.NotFound, "INVALID_KEY", "key not found"
	case errors.Is(err, service.ErrKeyRevoked):
		code, reason, message = codes.FailedPrecondition, "KEY_REVOKED", "key revoked"
	case errors.Is(err, service.ErrKeyExpired):
		code, reason, message = codes.FailedPrecondition, "KEY_EXPIRED", "key expired"
	case errors.Is(err, service.ErrKeyExhausted):
		code, reason, message = codes.FailedPrecondition, "KEY_EXHAUSTED", "key exhausted"
	case errors.Is(err, service.ErrKeyBusy):
		code, reason, message = codes.Aborted, "KEY_BUSY", "key busy"
	case errors.Is(err, service.ErrPageLimit):
		code, reason, message = codes.InvalidArgument, "PAGE_LIMIT", "page limit exceeded"
	case errors.Is(err, service.ErrDailyExportLimit):
		code, reason, message = codes.ResourceExhausted, "DAILY_EXPORT_LIMIT", "daily export limit exceeded"
	case errors.Is(err, service.ErrDailyPageLimit):
		code, reason, message = codes.ResourceExhausted, "DAILY_PAGE_LIMIT", "daily page limit exceeded"
	case errors.Is(err, service.ErrInvalidPages):
		code, reason, message = codes.InvalidArgument, "INVALID_ARGUMENT", "invalid page count"
	case errors.Is(err, service.ErrIdempotencyConflict):
		code, reason, message = codes.AlreadyExists, "IDEMPOTENCY_CONFLICT", "idempotency conflict"
	case errors.Is(err, service.ErrReservationNotFound):
		code, reason, message = codes.NotFound, "RESERVATION_NOT_FOUND", "reservation not found"
	case errors.Is(err, service.ErrReservationReleased):
		code, reason, message = codes.FailedPrecondition, "RESERVATION_RELEASED", "reservation already released"
	}

	st := status.New(code, message)
	withDetails, detailErr := st.WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: "license"})
	if detailErr != nil {
		return st.Err()
	}
	return withDetails.Err()
}

// Reason extracts the stable error reason from a gRPC error.
func Reason(err error) string {
	st, ok := status.FromError(err)
	if !ok {
		return ""
	}
	for _, detail := range st.Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok {
			return info.Reason
		}
	}
	return ""
}

// MapClientError converts a gRPC error back to a service sentinel where possible.
func MapClientError(err error) error {
	if err == nil {
		return nil
	}
	switch Reason(err) {
	case "INVALID_KEY":
		return service.ErrKeyNotFound
	case "KEY_REVOKED":
		return service.ErrKeyRevoked
	case "KEY_EXPIRED":
		return service.ErrKeyExpired
	case "KEY_EXHAUSTED":
		return service.ErrKeyExhausted
	case "KEY_BUSY":
		return service.ErrKeyBusy
	case "PAGE_LIMIT":
		return service.ErrPageLimit
	case "DAILY_EXPORT_LIMIT":
		return service.ErrDailyExportLimit
	case "DAILY_PAGE_LIMIT":
		return service.ErrDailyPageLimit
	case "IDEMPOTENCY_CONFLICT":
		return service.ErrIdempotencyConflict
	case "RESERVATION_NOT_FOUND":
		return service.ErrReservationNotFound
	case "RESERVATION_RELEASED":
		return service.ErrReservationReleased
	}
	return err
}
