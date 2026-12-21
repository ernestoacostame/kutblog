# ============================================================================
# KutBlog (Go) · Dockerfile
# Build context: KutBlog/GO/  (docker build -f Docker/Dockerfile .)
# ============================================================================
FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/kutblog .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/kutblog /usr/local/bin/kutblog
COPY Docker/config.docker.json /etc/kutblog/config.json
RUN mkdir -p /data
VOLUME ["/data"]
EXPOSE 8092
ENTRYPOINT ["/usr/local/bin/kutblog"]
CMD ["-config", "/etc/kutblog/config.json"]
