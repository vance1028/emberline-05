# syntax=docker/dockerfile:1

# Build stage: Go 1.26 toolchain (pinned, no "latest").
FROM golang:1.26-bookworm AS builder
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/ess-ops ./cmd/server

# Runtime stage: minimal image containing only the static binary.
FROM scratch
COPY --from=builder /out/ess-ops /ess-ops
WORKDIR /data
ENV ESS_DATA_FILE=/data/ess-ops.json
ENV ESS_HTTP_ADDR=:53993
EXPOSE 53993
ENTRYPOINT ["/ess-ops"]
