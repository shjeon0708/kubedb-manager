# syntax=docker/dockerfile:1
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/kubedb-manager-api ./cmd/server

# Distroless static: no shell, no package manager, runs as non-root (65532).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/kubedb-manager-api /kubedb-manager-api
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/kubedb-manager-api"]
