# ── Build stage ───────────────────────────────────────────────────────────────
FROM golang:1.26.12-alpine AS builder

# The image's toolchain matches go.mod (1.26.11), so never download another one.
# Bump the image tag together with go.mod's go directive.
ENV GOTOOLCHAIN=local

WORKDIR /app

# Leverage Docker layer caching: download deps before copying source
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

# Copy the rest of the application source code
COPY . .

# Build the binary
# - CGO_ENABLED=0: safe because modernc.org/sqlite is a pure-Go driver
# - trimpath: strips local file paths from the binary (security + reproducibility)
# - -s -w: strip debug info and DWARF tables → ~30% smaller binary
# The cache mounts keep Go's module and compile caches between builds, so a code
# change recompiles only the packages it touched instead of everything.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o server \
    ./cmd/server

# ── Final stage ───────────────────────────────────────────────────────────────
# TODO: pin both base images by digest (FROM image:tag@sha256:...) once resolved
# with network access; tags are mutable.
FROM alpine:3.22

# Runtime dependencies: timezone data + CA certificates (for HTTPS outbound calls)
RUN apk add --no-cache tzdata ca-certificates

# Create a non-root user to run the application
RUN addgroup -S appgroup && adduser -S appuser -G appgroup

WORKDIR /app

# Copy the compiled binary
COPY --from=builder /app/server .

# Copy HTML templates read by the template engine at runtime
COPY --from=builder /app/internal/interfaces/http/templates ./internal/interfaces/http/templates

# Copy static assets (CSS, JS, images)
COPY --from=builder /app/static ./static

# Copy the logo/header image used in PDF reports
COPY --from=builder /app/open_tdm.jpeg ./open_tdm.jpeg

# Copy favicon
COPY --from=builder /app/favicon.ico ./favicon.ico

# Transfer ownership to the non-root user
RUN chown -R appuser:appgroup /app

# Drop root privileges
USER appuser

# Note: for SQLite persistence mount a volume at /app:
#   docker run -v ./data:/app -p 8080:8080 <image-name>
EXPOSE 8080

# /health is the same path render.yaml uses. busybox wget ships with alpine.
HEALTHCHECK --interval=30s --timeout=3s --start-period=20s --retries=3 \
    CMD wget -qO- "http://127.0.0.1:${PORT:-8080}/health" >/dev/null || exit 1

# Use ENTRYPOINT so Docker properly forwards SIGTERM for graceful shutdown
ENTRYPOINT ["./server"]
