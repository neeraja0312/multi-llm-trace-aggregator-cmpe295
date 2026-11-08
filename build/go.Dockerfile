# One Dockerfile for every Go service: --build-arg SERVICE=receiver|processor|query|controlplane|fake-controlplane
FROM golang:1.27-alpine AS build
ARG SERVICE
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN case "$SERVICE" in \
      fake-controlplane) pkg=./controlplane/cmd/fake-controlplane ;; \
      controlplane) pkg=./controlplane/cmd/controlplane ;; \
      *) pkg=./$SERVICE/cmd/$SERVICE ;; \
    esac && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app "$pkg"

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
ENTRYPOINT ["/app"]
