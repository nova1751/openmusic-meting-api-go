# syntax=docker/dockerfile:1
# The admin UI is plain static output, so it is built once on the build host.
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web
WORKDIR /src/web/admin
RUN npm install -g pnpm@11.16.0
COPY web/admin/package.json web/admin/pnpm-lock.yaml web/admin/pnpm-workspace.yaml ./
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile
COPY web/admin ./
RUN pnpm run build

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web /src/internal/nativeadmin/ui/dist ./internal/nativeadmin/ui/dist
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false -ldflags="-s -w -X main.version=$VERSION" -o /out/meting ./cmd/meting
RUN install -d -m 0700 /out/data

FROM scratch AS runtime
LABEL org.opencontainers.image.licenses="MIT"
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/meting /usr/local/bin/meting
COPY LICENSE NOTICE.md /usr/share/doc/openmusic-meting/
# A named volume mounted here inherits this ownership, so the database is writable.
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
ENV LISTEN_ADDR=:3000
EXPOSE 3000
HEALTHCHECK --interval=15s --timeout=4s --retries=5 CMD ["/usr/local/bin/meting", "-healthcheck"]
ENTRYPOINT ["/usr/local/bin/meting"]
