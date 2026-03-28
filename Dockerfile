FROM golang:1.23-alpine AS builder

RUN apk add --no-cache git

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o /swiftpmcache ./cmd/swiftpmcache

FROM alpine:3.21

RUN apk add --no-cache git ca-certificates

COPY --from=builder /swiftpmcache /usr/local/bin/swiftpmcache

VOLUME /data
EXPOSE 8080

ENTRYPOINT ["swiftpmcache"]
CMD ["-config", "/etc/swiftpmcache/config.toml"]
