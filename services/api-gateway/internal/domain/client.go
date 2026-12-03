package domain

import (
	"context"
	"net/http"
)

// DownstreamClient abstracts HTTP communication with downstream microservices.
type DownstreamClient interface {
	Forward(ctx context.Context, service ServiceName, method, path string, body []byte, headers http.Header) (DownstreamResponse, error)
	CheckHealth(ctx context.Context, service ServiceName) ServiceHealth
	RegisteredServices() []ServiceName
}

// DecisionClient abstracts low-latency gRPC authorization calls to decision-service.
type DecisionClient interface {
	Authorize(ctx context.Context, req TransactionAuthorizeRequest, requestID string) (DownstreamResponse, error)
}
