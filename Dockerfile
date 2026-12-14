FROM golang:1.26.12-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/workbench ./cmd/workbench
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/* && mkdir -p /data && chown 65532:65532 /data
COPY --from=build /out/workbench /workbench
USER 65532:65532
ENV WORKBENCH_CONFIG=/config/config.json
EXPOSE 8080
ENTRYPOINT ["/workbench"]
