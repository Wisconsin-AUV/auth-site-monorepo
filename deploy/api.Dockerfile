FROM --platform=$BUILDPLATFORM node:22-slim AS web
WORKDIR /src
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml web/.npmrc ./
# @wisconsin-auv/ui is private, so this needs the token that `just ui-login` saves.
RUN --mount=type=secret,id=npmrc,target=/root/.npmrc,required=true pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.26 AS build
ARG VERSION=dev
ARG TARGETARCH
WORKDIR /src
COPY api/go.mod api/go.sum* ./
RUN go mod download
COPY api/ ./
RUN CGO_ENABLED=0 GOARCH=$TARGETARCH go build -ldflags "-s -w -X main.version=${VERSION}" -o /out/auth ./cmd/api

FROM debian:bookworm-slim
# pg_dump must be at least the server's major version, which is newer than
# Debian ships, so it comes from the PostgreSQL apt repository. Keep it in step
# with the postgres image in docker-compose.yml.
ARG PG_MAJOR=17
ADD https://www.postgresql.org/media/keys/ACCC4CF8.asc /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && chmod 644 /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc \
    && echo "deb [signed-by=/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc] https://apt.postgresql.org/pub/repos/apt bookworm-pgdg main" \
        > /etc/apt/sources.list.d/pgdg.list \
    && apt-get update \
    && apt-get install -y --no-install-recommends postgresql-client-${PG_MAJOR} \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/auth /usr/local/bin/auth
COPY --from=web /src/dist /srv/web
ENV AUTH_WEB_DIR=/srv/web
USER nobody
EXPOSE 8080
ENTRYPOINT ["auth"]
