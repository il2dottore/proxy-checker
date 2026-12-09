# Single ProxyProbe image: every sub-command, distroless, non-root.
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/proxyprobe ./cmd/proxyprobe

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/proxyprobe /proxyprobe
# Source lists the worker reads; the relative data/... defaults resolve from /.
COPY data/ /data/
WORKDIR /
ENTRYPOINT ["/proxyprobe"]
