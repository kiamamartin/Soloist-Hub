# soloist-hub image. Usage: deploy/docker/README.md.
# Soloist is not in here and must not be added (AGENTS.md hard rule 6).

# Keep in step with BUN_VERSION in tools/versions.env.
FROM oven/bun:1.4.5-slim@sha256:b780593f3e10918cbdaec3d5a08d52224b9198069a65eb47812085c2ec007643 AS web
WORKDIR /src/web
COPY web/package.json web/bun.lock web/bunfig.toml ./
RUN bun install --frozen-lockfile
COPY web ./
RUN bun run build

# Keep in step with the toolchain in go.mod.
FROM golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist web/dist
ARG VERSION=0.0.0-dev
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=${VERSION}" -o /soloist-hub ./cmd/soloist-hub

# The hub itself is static. openssl is for `cert issue`; libatomic1 lets it run
# the host's `soloist --version` to read the build's expiry date.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates libatomic1 openssl \
  && rm -rf /var/lib/apt/lists/* \
  && groupadd --gid 65532 hub \
  && useradd --uid 65532 --gid hub --create-home hub \
  && install -d -o hub -g hub -m 700 /home/hub/.local/share/soloist-hub \
  && install -d /home/hub/.local/bin /home/hub/.config/soloist-hub
COPY --from=build /soloist-hub /usr/local/bin/soloist-hub
USER 65532:65532
ENV HOME=/home/hub
WORKDIR /home/hub
VOLUME /home/hub/.local/share/soloist-hub
ENTRYPOINT ["soloist-hub"]
CMD ["serve"]
