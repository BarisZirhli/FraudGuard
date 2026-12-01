FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/monitoring-service .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/monitoring-service /usr/local/bin/monitoring-service
EXPOSE 8088
CMD ["monitoring-service"]
