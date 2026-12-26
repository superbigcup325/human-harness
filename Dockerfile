# syntax=docker/dockerfile:1
FROM node:24.24.0-bookworm-slim AS frontend
WORKDIR /src
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM golang:1.26.12-bookworm AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY skills/intent-routing/ ./skills/intent-routing/
RUN CGO_ENABLED=0 go build -trimpath -o /out/workbench ./cmd/workbench

FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/* \
    && install -d -m 0750 -o 65532 -g 65532 /data
COPY LICENSE /usr/share/doc/team-workbench-bot/LICENSE
COPY --from=backend /out/workbench /workbench
COPY --from=frontend /src/dist/ /frontend/
USER 65532:65532
ENV WORKBENCH_CONFIG=/config/config.json \
    WORKBENCH_FRONTEND_DIR=/frontend
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
    CMD ["curl", "--fail", "--silent", "--show-error", "--max-time", "2", "http://127.0.0.1:8080/healthz"]
ENTRYPOINT ["/workbench"]
