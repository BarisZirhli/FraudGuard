FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY proto ./proto
COPY services/decision-service/go.mod services/decision-service/go.sum ./services/decision-service/
WORKDIR /src/services/decision-service
RUN go mod download
COPY services/decision-service .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/decision-service .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/decision-service /usr/local/bin/decision-service
EXPOSE 8084 9084
CMD ["decision-service"]
