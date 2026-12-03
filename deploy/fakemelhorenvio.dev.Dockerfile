# The fake Melhor Envio for the dev stack and Playwright (ADR 0038, amendment A16):
# docker-compose.dev.yml builds it, and nothing else does. It is NOT part of
# api.Dockerfile, so no production image ever carries it.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY backend/ ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/fakemelhorenvio ./cmd/fakemelhorenvio

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/fakemelhorenvio /fakemelhorenvio
USER nonroot:nonroot
EXPOSE 8083
ENTRYPOINT ["/fakemelhorenvio"]
