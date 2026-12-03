FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY proto ./proto
COPY services/rule-engine/go.mod services/rule-engine/go.sum ./services/rule-engine/
WORKDIR /src/services/rule-engine
RUN go mod download
COPY services/rule-engine .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/rule-engine .

FROM alpine:3.21
WORKDIR /app
COPY --from=builder /bin/rule-engine /usr/local/bin/rule-engine
EXPOSE 8082 9082
CMD ["rule-engine"]
