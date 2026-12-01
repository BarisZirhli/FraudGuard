FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/rule-engine .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/rule-engine /usr/local/bin/rule-engine
EXPOSE 8082
CMD ["rule-engine"]
