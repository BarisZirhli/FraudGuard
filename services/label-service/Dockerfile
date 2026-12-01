FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/label-service .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/label-service /usr/local/bin/label-service
EXPOSE 8087
CMD ["label-service"]
