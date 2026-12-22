# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS builder
WORKDIR /src

RUN apk add --no-cache ca-certificates tzdata
COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
COPY graph ./graph
COPY db ./db

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/twiggyd ./cmd/twiggyd \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/seed ./cmd/seed

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 10001 appuser
WORKDIR /app
COPY --from=builder /out/twiggyd /usr/local/bin/twiggyd
COPY --from=builder /out/seed /usr/local/bin/seed
COPY db/migrations ./db/migrations

USER appuser
ENV PORT=8080
EXPOSE 8080
CMD ["/usr/local/bin/twiggyd"]
