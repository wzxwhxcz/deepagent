FROM golang:1.24-alpine AS builder

WORKDIR /src

COPY go.mod ./
RUN go mod download

COPY cmd ./cmd

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o /out/server ./cmd/server

FROM alpine:3.21

RUN apk add --no-cache ca-certificates && \
    adduser -D -H -u 10001 appuser && \
    mkdir -p /app/data && \
    chown -R appuser:appuser /app

WORKDIR /app

COPY --from=builder /out/server /app/server

ENV PORT=8080
ENV CONFIG_FILE=/app/data/admin-config.json

EXPOSE 8080

USER appuser

ENTRYPOINT ["/app/server"]
