# Multi-stage build: UI -> Go binary with the UI embedded -> small runtime image.
# Build from the repository root (see .dockerignore).

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json ./
RUN npm install
COPY web/ ./
# vite.config.ts writes the UI into ../server/webdist
RUN mkdir -p /src/server/webdist && npm run build

FROM golang:1.23-alpine AS server
WORKDIR /src/server
COPY server/ ./
COPY --from=web /src/server/webdist ./webdist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/code-viewer .

FROM alpine:3.20
RUN apk add --no-cache git ca-certificates
# Mounted repositories are owned by the host user, not by the container user.
ENV GIT_CONFIG_COUNT=1 \
    GIT_CONFIG_KEY_0=safe.directory \
    GIT_CONFIG_VALUE_0='*' \
    CV_TRASH_DIR=/trash
COPY --from=server /out/code-viewer /usr/local/bin/code-viewer
RUN mkdir -p /repo /trash && chmod 1777 /trash
WORKDIR /repo
# Bind inside the container on all interfaces; the host publishes it on 127.0.0.1 only.
EXPOSE 8765
ENTRYPOINT ["/usr/local/bin/code-viewer"]
CMD ["-repo", "/repo", "-addr", "0.0.0.0:8765"]
