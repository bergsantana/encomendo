# Caddy with the Cloudflare DNS module, for the wildcard certificate of the
# store pages (*.BASE_DOMAIN needs a DNS-01 challenge; ADR 0033, "Delivery").
# Built and pushed as {IMAGE_REPO}/caddy by release.yml, like api and web.
#   docker build -f deploy/caddy/Dockerfile deploy/caddy

FROM caddy:2.11-builder AS build
# The base images are pinned to a minor version (patch releases come with a
# rebuild) and the module to an exact tag: a DNS provider module sees the
# zone's API token, so it changes only when we choose to.
RUN xcaddy build --with github.com/caddy-dns/cloudflare@v0.2.4

FROM caddy:2.11-alpine
COPY --from=build /usr/bin/caddy /usr/bin/caddy
# The Caddyfile is mounted by compose (deploy/docker-compose.prod.yml).
