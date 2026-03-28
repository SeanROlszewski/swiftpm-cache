FROM golang:1.23-alpine AS builder

RUN apk add --no-cache git

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o /swift-package-server ./cmd/swift-package-server

FROM alpine:3.21

RUN apk add --no-cache git ca-certificates

COPY --from=builder /swift-package-server /usr/local/bin/swift-package-server

VOLUME /data
EXPOSE 8080

ENTRYPOINT ["swift-package-server"]
CMD ["-config", "/etc/swift-package-server/config.toml"]
