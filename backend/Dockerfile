# ==============================================================================
# AgriConnect API (Render / production). Two stages: build, then a distroless image that runs as a non-root user with no shell.
# The base images are pinned by digest (Dependabot proposes new digests); the Go version matches go.mod.
# ==============================================================================

# Stage 1: build
FROM golang:1.26.11-alpine@sha256:ae52b5bc6ed045a9ed26ab03dc19327a802a9cc9aa8b27ed57f5c6b60579b0bb AS builder
WORKDIR /app
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
# Static binary, no debug info, no local file paths in it (-trimpath), and the module versions embedded for `go version -m`.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-w -s" -o /app/server ./cmd/api
# the uploads folder, owned by the runtime user (65532 = "nonroot" in the distroless image)
RUN mkdir -p /app/uploads && chown 65532:65532 /app/uploads

# Stage 2: runtime. distroless "static" has CA certificates and time-zone data, and nothing else.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
WORKDIR /app
COPY --from=builder /app/server /app/server
COPY --from=builder --chown=65532:65532 /app/uploads /app/uploads
USER 65532:65532
EXPOSE 8080
ENV PORT=8080 UPLOAD_DIR=/app/uploads
ENTRYPOINT ["/app/server"]
