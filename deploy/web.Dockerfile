# Builds the admin and store apps and serves both from one unprivileged nginx.
#   docker build -f deploy/web.Dockerfile .

FROM node:22-alpine AS build
WORKDIR /src
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
COPY web/apps/admin/package.json apps/admin/
COPY web/apps/store/package.json apps/store/
COPY web/packages/api/package.json packages/api/
COPY web/packages/storefront/package.json packages/storefront/
COPY web/packages/ui/package.json packages/ui/
RUN pnpm install --frozen-lockfile
COPY web/ ./
# Baked into the bundles (Vite reads them at build time). The base domain is
# the one store hosts hang from; an empty Google client id turns "Continuar
# com o Google" off (ADR 0033). Neither is a secret: both reach the browser.
ARG VITE_STORE_BASE_DOMAIN=encomendo.com.br
ARG VITE_GOOGLE_CLIENT_ID=
ENV VITE_STORE_BASE_DOMAIN=$VITE_STORE_BASE_DOMAIN \
    VITE_GOOGLE_CLIENT_ID=$VITE_GOOGLE_CLIENT_ID
RUN pnpm -r build

FROM nginxinc/nginx-unprivileged:1.31-alpine
# The image entrypoint fills these into the template at start (only these:
# nginx's own $variables stay):
#   ADMIN_HOST    the admin app's host;
#   BASE_DOMAIN   store hosts are {slug}.BASE_DOMAIN, the client area is
#                 conta.BASE_DOMAIN (the CSP names both);
#   STORAGE_HOST  where photo redirects land (the object store's host[:port]),
#                 the one other site a store page may load images from.
COPY deploy/web/nginx.conf.template /etc/nginx/templates/default.conf.template
ENV ADMIN_HOST=admin.localhost
ENV BASE_DOMAIN=localhost
ENV STORAGE_HOST=localhost:9000
ENV NGINX_ENVSUBST_FILTER=^(ADMIN_HOST|BASE_DOMAIN|STORAGE_HOST)$
COPY --from=build /src/apps/admin/dist /usr/share/nginx/admin
COPY --from=build /src/apps/store/dist /usr/share/nginx/store
EXPOSE 8080
