FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/verification-service .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/verification-service /usr/local/bin/verification-service
EXPOSE 8085
CMD ["verification-service"]
