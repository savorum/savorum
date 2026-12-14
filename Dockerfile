# syntax=docker/dockerfile:1.7

ARG GO_VERSION=1.27.5
ARG NODE_VERSION=26.15.0

# Release builds supply the verified frontend through the web build context.
FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-bookworm@sha256:b355f0cc26c413eda7a4e04be3d14a992b5aa37ee2a5d772f626f01f77c47255 AS web
WORKDIR /src
COPY scripts/corepack/package.json scripts/corepack/package-lock.json /opt/corepack/
ENV PATH="/opt/corepack/node_modules/.bin:${PATH}"
RUN npm ci --prefix /opt/corepack --ignore-scripts --no-fund --no-audit \
    && /opt/corepack/node_modules/.bin/corepack enable --install-directory /usr/local/bin
COPY web/package.json web/
COPY scripts/bootstrap-pnpm.sh /opt/bootstrap-pnpm.sh
RUN sh /opt/bootstrap-pnpm.sh
COPY api/openapi.json api/
COPY internal/recipetext/vocabulary.json internal/recipetext/vocabulary.json
COPY internal/recipetext/wording/ internal/recipetext/wording/
COPY testdata/golden/shopping-text.json testdata/golden/
COPY web/ web/
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm --dir web install --frozen-lockfile && pnpm --dir web run build

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=development
ARG REVISION=

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/internal/webui/dist internal/webui/dist
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -tags nodynamic \
    -ldflags="-s -w -X github.com/savorum/savorum/internal/buildinfo.Version=${VERSION} -X github.com/savorum/savorum/internal/buildinfo.Revision=${REVISION}" \
    -o /out/savorum ./cmd/savorum
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go run -trimpath -tags nodynamic ./cmd/savorum admin compatibility > /out/savorum-compatibility.json
RUN mkdir -p /out/data /out/tmp && chmod 0750 /out/data && chmod 1777 /out/tmp

FROM alpine:3.25.0@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc AS runtime
ARG VERSION=development
ARG REVISION=
ARG WEB_BUNDLE_SHA256=
RUN apk add --no-cache \
       bash=5.3.9-r2 \
       ca-certificates-bundle=20261020-r0 \
       setpriv=2.42.4-r3 \
       zlib=1.4-r0 \
    && addgroup -g 65532 savorum \
    && adduser -D -H -h /data -s /bin/bash -u 65532 -G savorum savorum \
    && ln -s /savorum /usr/local/bin/savorum

LABEL org.opencontainers.image.title="Savorum" \
      org.opencontainers.image.source="https://github.com/savorum/savorum" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.version=$VERSION \
      org.opencontainers.image.revision=$REVISION \
      io.savorum.web-bundle-sha256=$WEB_BUNDLE_SHA256

COPY --from=build /out/savorum /savorum
COPY --from=build /out/savorum-compatibility.json /savorum-compatibility.json
COPY --from=build --chown=65532:65532 /out/data /data
COPY --from=build /out/tmp /tmp

USER 65532:65532
VOLUME ["/data"]
EXPOSE 8080
ENV SAVORUM_DATABASE=/data/savorum.db \
    SAVORUM_ASSETS=/data/assets \
    SAVORUM_LISTEN=0.0.0.0:8080 \
    TMPDIR=/data
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/savorum", "healthcheck"]
ENTRYPOINT ["/savorum"]
CMD ["serve"]

# The OCR helper links against Alpine's ONNX Runtime C API on the target platform
# while keeping the main savorum binary CGO-free.
FROM golang:${GO_VERSION}-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS go-alpine

FROM alpine:3.25.0@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc AS ocr-build
COPY --from=go-alpine /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}"
RUN apk add --no-cache \
       build-base=0.5-r4 \
       onnxruntime-dev=1.30.0-r0
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/savorum-ocr/ cmd/savorum-ocr/
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath -tags onnxruntime \
    -ldflags="-s -w" \
    -o /out/savorum-ocr ./cmd/savorum-ocr

FROM --platform=$BUILDPLATFORM alpine:3.25.0@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc AS ocr-models
RUN apk add --no-cache \
       ca-certificates-bundle=20261020-r0 \
       curl=8.23.0-r0
COPY scripts/fetch-ocr-models.sh scripts/ocr-models.sha256 /opt/ocr/
RUN sh /opt/ocr/fetch-ocr-models.sh /models

# The documents target adds Poppler, PaddleOCR via ONNX Runtime, and Tesseract
# for multilingual PDF and photo import:
#   docker build --target documents -t savorum:documents .
FROM runtime AS documents
USER 0:0
RUN apk add --no-cache \
       onnxruntime=1.30.0-r0 \
       poppler-utils=25.12.0-r1 \
       tesseract-ocr=5.5.5-r0 \
       font-dejavu=2.37-r6
COPY --from=ocr-build /out/savorum-ocr /usr/local/bin/savorum-ocr
COPY --from=ocr-models /models/*.onnx /usr/share/savorum-ocr/
COPY --from=ocr-models /models/tessdata/*.traineddata /usr/share/tessdata/
ENV SAVORUM_OCR_MODELS=/usr/share/savorum-ocr

LABEL org.opencontainers.image.description="Self-hosted recipe manager with PDF and photo import"
USER 65532:65532

FROM runtime AS minimal
LABEL org.opencontainers.image.description="Self-hosted recipe manager"
