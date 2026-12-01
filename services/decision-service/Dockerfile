FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/decision-service .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/decision-service /usr/local/bin/decision-service
EXPOSE 8084
CMD ["decision-service"]
