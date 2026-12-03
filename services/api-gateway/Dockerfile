FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY proto ./proto
COPY services/api-gateway/go.mod services/api-gateway/go.sum ./services/api-gateway/
WORKDIR /src/services/api-gateway
RUN go mod download
COPY services/api-gateway .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/api-gateway .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/api-gateway /usr/local/bin/api-gateway
EXPOSE 8080
CMD ["api-gateway"]
