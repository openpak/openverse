# Multi-stage, cross-compiled; one Postgres driver (pgx), otherwise standard library. Templates, the stylesheet and the font are
# embedded in the binary.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/openverse ./cmd/openverse

FROM alpine:3.20@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc
RUN apk add --no-cache ca-certificates tzdata ffmpeg && adduser -D -u 65532 -h /app app
COPY --from=build /out/openverse /app/openverse
USER 65532:65532
ENV OPENVERSE_ADDR=:20195
EXPOSE 20195
ENTRYPOINT ["/app/openverse"]
