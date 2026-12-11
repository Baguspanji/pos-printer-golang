# syntax=docker/dockerfile:1

# =============================================================================
# Cross-compile the POS printer middleware into a native Windows executable.
# The build runs inside a Linux container, so you do NOT need a Windows Docker
# host or a Go/Windows toolchain on your machine.
#
#   docker build --target export --output dist .        # -> dist/pos-printer-windows.exe
#   docker compose run --rm build-windows                # -> dist/pos-printer-windows.exe
# =============================================================================

FROM golang:1.24-alpine AS builder

WORKDIR /src

# Cache the module layer first so incremental rebuilds stay fast.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# golang.org/x/sys/windows is pure Go, so CGO_ENABLED=0 is enough.
# -s -w strip debug info to keep the binary small.
RUN CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/pos-printer-windows.exe .

# Windows on ARM (optional — uncomment and re-run the commands above):
# RUN CGO_ENABLED=0 GOOS=windows GOARCH=arm64 \
#     go build -trimpath -ldflags="-s -w" -o /out/pos-printer-windows-arm64.exe .

# -----------------------------------------------------------------------------
# Export stage: holds only the finished binary so it can be copied out with
# `docker build --target export --output dist .`
# -----------------------------------------------------------------------------
FROM scratch AS export
COPY --from=builder /out/ /