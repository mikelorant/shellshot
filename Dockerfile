# syntax=docker/dockerfile:1
#
# shellshot container image, built from a checkout:
#
#   docker build --build-arg VERSION="$(git describe --tags --always --dirty)" -t shellshot:dev .
#
# Works for linux/amd64 and linux/arm64 (each platform builds natively or under emulation).

# ---- build: the shellshot binary, without cgo ----
FROM golang:1.27-bookworm AS build

ARG VERSION=dev

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
ENV CGO_ENABLED=0
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath \
      -ldflags "-s -w -X github.com/mikelorant/shellshot/internal/cli.Version=${VERSION}" \
      -o /out/shellshot ./cmd/shellshot

# ---- runtime: the binary is static; fonts are embedded ----
FROM debian:bookworm-slim

ARG VERSION=dev
ARG REVISION=unknown
LABEL org.opencontainers.image.title="shellshot" \
      org.opencontainers.image.source="https://github.com/mikelorant/shellshot" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"

# bash comes with the base image; the binary is static.
RUN useradd --uid 1000 --create-home --shell /bin/bash shellshot \
 && install -d -o shellshot -g shellshot /work

COPY --from=build /out/shellshot /usr/local/bin/shellshot
COPY LICENSE NOTICE /usr/share/doc/shellshot/

ENV TERM=xterm-256color LANG=C.UTF-8 SHELL=/bin/bash
USER shellshot
WORKDIR /work
ENTRYPOINT ["shellshot"]
CMD ["--help"]
