FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/transaction-service .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/transaction-service /usr/local/bin/transaction-service
EXPOSE 8081
CMD ["transaction-service"]
