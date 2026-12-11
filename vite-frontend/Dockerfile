# 多阶段构建 - 构建阶段
# CVE-2026-111497: use the patched Node.js Brotli decoder during builds.
FROM --platform=$BUILDPLATFORM node:22.23.4-alpine AS builder

WORKDIR /app

COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN corepack enable pnpm && pnpm install --frozen-lockfile

COPY . .

# Release metadata baked into the bundle (footer version + update check).
# CI / deploy.sh pass --build-arg VITE_APP_VERSION=<tag> --build-arg VITE_GITHUB_REPO=<url>.
# Vite reads .env.production.local with higher priority than .env.production,
# so only write a key when the build arg is set: an empty arg must not clobber
# the committed defaults.
ARG VITE_APP_VERSION=
ARG VITE_GITHUB_REPO=
RUN [ -z "$VITE_APP_VERSION" ] || echo "VITE_APP_VERSION=$VITE_APP_VERSION" >> .env.production.local; \
    [ -z "$VITE_GITHUB_REPO" ] || echo "VITE_GITHUB_REPO=$VITE_GITHUB_REPO" >> .env.production.local

RUN pnpm run build

# 生产阶段
FROM nginx:stable-alpine AS production-stage

COPY nginx.conf /etc/nginx/nginx.conf

COPY --from=builder /app/dist /usr/share/nginx/html

EXPOSE 80

CMD ["nginx", "-g", "daemon off;"]
