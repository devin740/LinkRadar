# LinkRadar: one image for web, worker and migrate roles.
# Prebuilt multi-arch images: ghcr.io/devin740/linkradar (see .github/workflows/docker.yml).
FROM --platform=$BUILDPLATFORM golang:1.25.5-bookworm@sha256:d9132cce84391efab786495288756d60e1da215b1f94e87860aeefc3d4c45b6d AS build
WORKDIR /src
# Override with e.g. --build-arg GOPROXY=https://goproxy.cn,direct where proxy.golang.org is unreachable.
ARG GOPROXY=https://proxy.golang.org,direct
ENV CGO_ENABLED=0 GOFLAGS=-trimpath GOPROXY=${GOPROXY}
# cross-compiled on the build machine for every target platform (amd64, arm64)
ARG TARGETOS=linux TARGETARCH=amd64
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags="-s -w" -o /out/linkradar ./cmd/linkradar

# pg_dump/pg_restore 16 for backups from the admin page (Debian's own client is 15, which
# cannot dump a 16 server); taken from the same PostgreSQL image the stack already uses.
FROM postgres:16.16-bookworm@sha256:cd0e9518bda5f2ea667ff84d22795d089720c883f288e215d97ce57437e8ef37 AS pgtools
RUN mkdir -p /out/lib && cp /usr/lib/postgresql/16/bin/pg_dump /usr/lib/postgresql/16/bin/pg_restore /out/ \
    && cp -L "$(ldconfig -p | awk '/libpq\.so\.5 /{print $NF; exit}')" /out/lib/libpq.so.5

FROM debian:bookworm-slim@sha256:88200866dfff7ea7f5cbcb6ec7c8a701889efe6fe859fe64d6990e4b07ea4171
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata curl \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10001 --home /app linkradar
WORKDIR /app
COPY --from=build /out/linkradar /usr/local/bin/linkradar
COPY --from=pgtools /out/ /usr/local/pgtools/
RUN mkdir -p /app/backups && chown linkradar /app/backups
# Offline fixtures are only used by `linkradar demo-load` when LR_DEMO_MODE=true.
COPY testdata/fixtures /app/testdata/fixtures
COPY NOTICE.md LICENSE /app/
USER linkradar
ENV LR_LISTEN=:8080
EXPOSE 8080
ENTRYPOINT ["linkradar"]
CMD ["web"]
