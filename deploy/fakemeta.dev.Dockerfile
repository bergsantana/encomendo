# The fake Meta for the dev stack and the e2e (ADR 0043):
# docker-compose.dev.yml builds it, and nothing else does. It is NOT part of
# api.Dockerfile, so no production image ever carries it.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY backend/ ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/fakemeta ./cmd/fakemeta

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/fakemeta /fakemeta
USER nonroot:nonroot
EXPOSE 8085
ENTRYPOINT ["/fakemeta"]
