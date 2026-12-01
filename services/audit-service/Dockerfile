FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/audit-service .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/audit-service /usr/local/bin/audit-service
EXPOSE 8086
CMD ["audit-service"]
