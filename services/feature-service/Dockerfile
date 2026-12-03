FROM golang:1.24-alpine AS builder
WORKDIR /workspace
COPY proto ./proto
COPY services/feature-service/go.mod services/feature-service/go.sum* ./services/feature-service/
WORKDIR /workspace/services/feature-service
RUN go mod download
COPY services/feature-service .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/feature-service .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/feature-service /usr/local/bin/feature-service
EXPOSE 8083 9083
CMD ["feature-service"]
