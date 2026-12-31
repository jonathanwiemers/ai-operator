# Operator image: the operator (/manager) and the web UI (/ui).

# The web UI's Vue app, embedded into /ui.
FROM --platform=$BUILDPLATFORM node:26-bookworm-slim AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api/ api/
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web /web/dist/ web/dist/
# Declared late so the layers above are shared by all target platforms.
ARG TARGETOS TARGETARCH
# The release (YEAR.MONTH.N) the operator and the UI report; the operator compares it with the tags
# of --self-project; the release jobs set it, a local build is "dev".
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/ui ./cmd/ui
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/manager ./cmd/operator
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/oidc-broker ./cmd/oidc-broker

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/manager /manager
COPY --from=build /out/ui /ui
COPY --from=build /out/oidc-broker /oidc-broker
USER 65532:65532
ENTRYPOINT ["/manager"]
