# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X github.com/master2sid2/homedash/internal/version.Version=${VERSION}" -o /out/homedash ./cmd/homedash && mkdir -p /out/data

# ffmpeg reads the camera streams. Source plugins may need more programs: add them here.
FROM alpine:3.22
RUN apk add --no-cache ca-certificates ffmpeg tzdata
COPY --from=build /out/homedash /usr/local/bin/homedash
COPY --from=build --chown=65532:65532 /out/data /data
ENV HOMEDASH_DATA_DIR=/data HOMEDASH_LISTEN=:8080
USER 65532:65532
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=6s --start-period=10s CMD ["/usr/local/bin/homedash", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/homedash"]
