# The build stage runs on the build machine's own platform and cross-compiles, so a multi-arch
# build needs no QEMU. The result is one static binary on distroless (CA certificates, no shell).
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS
ARG TARGETARCH
# The release tag (v1.2.3), passed by CI as a build argument; a local build reports "dev".
ARG VERSION=
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/ollama-usage-exporter .

FROM gcr.io/distroless/static-debian12:nonroot

LABEL org.opencontainers.image.title="ollama-usage-exporter" \
      org.opencontainers.image.description="Pushes Ollama cloud usage and plan limits to Prometheus by remote_write" \
      org.opencontainers.image.source="https://github.com/vinitu/ollama-usage-exporter" \
      org.opencontainers.image.licenses="MIT"

COPY --from=build /out/ollama-usage-exporter /ollama-usage-exporter

# 65532 is distroless "nonroot": no home directory to write, nothing to write anyway.
USER 65532:65532

ENTRYPOINT ["/ollama-usage-exporter"]
