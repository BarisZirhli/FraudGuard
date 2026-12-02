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
