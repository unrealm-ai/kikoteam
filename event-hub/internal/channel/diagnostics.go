package channel

import (
	"context"
	"errors"
	"net"
)

// WorkerFailure adds only fixed operation names. It does not change retry,
// worker cancellation, or ownership of admitted deliveries.
type WorkerFailure struct {
	Worker, Operation string
	err               error
}

func (e *WorkerFailure) Error() string { return e.err.Error() }
func (e *WorkerFailure) Unwrap() error { return e.err }

func workerFailure(worker, operation string, err error) error {
	if err == nil {
		return nil
	}
	var failure *WorkerFailure
	if errors.As(err, &failure) {
		return err
	}
	return &WorkerFailure{Worker: worker, Operation: operation, err: err}
}

type backendFailure string

// Keep the existing caller-facing error text; only the exit log consumes the category.
func (e backendFailure) Error() string {
	if e == backendInvalidResponse {
		return "invalid channel backend response"
	}
	return "channel backend unavailable"
}

const (
	backendCanceled        backendFailure = "channel backend canceled"
	backendTimeout         backendFailure = "channel backend timeout"
	backendUnavailable     backendFailure = "channel backend unavailable"
	backendInvalidResponse backendFailure = "invalid channel backend response"
)

func classifyBackendFailure(err error) error {
	var network net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return backendCanceled
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return backendTimeout
	default:
		return backendUnavailable
	}
}

func BackendFailureAttrs(err error) (code string, httpStatus int) {
	var httpErr *BackendError
	switch {
	case errors.As(err, &httpErr):
		return "backend_http_error", httpErr.Status
	case errors.Is(err, backendCanceled):
		return "backend_canceled", 0
	case errors.Is(err, backendTimeout):
		return "backend_timeout", 0
	case errors.Is(err, backendUnavailable):
		return "backend_unavailable", 0
	case errors.Is(err, backendInvalidResponse):
		return "backend_invalid_response", 0
	default:
		return "", 0
	}
}
