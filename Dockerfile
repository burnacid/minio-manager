# The build stages run on the build machine's own platform and cross-compile,
# so multi-platform images (amd64 + arm64) build quickly without emulation.

# --- frontend ---
FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# --- backend ---
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/minio-manager ./cmd/minio-manager \
    && mkdir -p /out/data

# --- runtime ---
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/minio-manager /minio-manager
# Accounts and (encrypted) server credentials live here; mount a volume.
COPY --from=build --chown=65532:65532 /out/data /data
ENV DATA_DIR=/data
VOLUME /data
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/minio-manager"]
