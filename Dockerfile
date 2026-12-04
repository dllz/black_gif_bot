# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/black-gif-bot ./cmd/black-gif-bot \
 && mkdir /out/config

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/black-gif-bot /black-gif-bot
# Writable by nonroot so a volume mounted here (for STATS_DB) inherits the right owner.
COPY --from=build --chown=65532:65532 /out/config /config
USER nonroot
ENTRYPOINT ["/black-gif-bot"]
