FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/feature-service .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/feature-service /usr/local/bin/feature-service
EXPOSE 8083
CMD ["feature-service"]
