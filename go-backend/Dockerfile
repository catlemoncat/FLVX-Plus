# CVE-2026-111943: crypto/x509 is linked into paneld; rebuild with the fixed Go release.
FROM golang:1.26.10-bookworm AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG TARGETOS
ARG TARGETARCH
ARG KEYGEN_ACCOUNT_ID
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} env ${TARGETARCH:+GOARCH=${TARGETARCH}} go build -ldflags="-X 'go-backend/internal/license.AccountID=${KEYGEN_ACCOUNT_ID}'" -o /out/paneld ./cmd/paneld

# The docker CLI is only needed by the legacy in-panel self-upgrade, which
# requires /var/run/docker.sock to be mounted. Release builds pass
# --build-arg WITH_DOCKER_CLI=0 to leave it out of the image.
FROM docker:28-cli AS dockercli

FROM debian:bookworm-slim AS clitools
ARG WITH_DOCKER_CLI=1
COPY --from=dockercli /usr/local/bin/docker /tmp/cli/bin/docker
COPY --from=dockercli /usr/local/libexec/docker/cli-plugins/docker-compose /tmp/cli/plugins/docker-compose
RUN if [ "$WITH_DOCKER_CLI" != "1" ]; then rm -rf /tmp/cli && mkdir -p /tmp/cli/bin /tmp/cli/plugins; fi

FROM debian:bookworm-slim
WORKDIR /app
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates wget util-linux \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system --gid 10001 paneld \
    && useradd --system --uid 10001 --gid paneld --home-dir /app --shell /usr/sbin/nologin paneld \
    && mkdir -p /app/data /app/agent \
    && chown -R paneld:paneld /app
COPY --from=builder /out/paneld /app/paneld
COPY --from=clitools /tmp/cli/bin/ /usr/local/bin/
COPY --from=clitools /tmp/cli/plugins/ /usr/local/libexec/docker/cli-plugins/
COPY docker-entrypoint.sh /app/docker-entrypoint.sh
RUN chmod 0755 /app/docker-entrypoint.sh /app/paneld

ENV SERVER_ADDR=:6365
EXPOSE 6365
# Drops to the unprivileged `paneld` user after fixing /app/data ownership.
# PANEL_RUN_AS_ROOT=1 keeps root (only for deployments that mount docker.sock
# for the legacy in-panel self-upgrade).
ENTRYPOINT ["/app/docker-entrypoint.sh", "/app/paneld"]
