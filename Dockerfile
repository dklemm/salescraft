# The crmd image (docs/SPEC.md §4.6): the web app built with Node, crmd built with Go with the web app
# embedded (server/internal/webui), and the binary alone on distroless static, run as non-root.
# Base images are pinned by digest (the multi-arch index); their tags follow mise.toml (Node, Go) and
# move together with it. Build from the repository root: `docker build -t crm .` (make image).
#
# Plain Dockerfile syntax only (no BuildKit-only mounts), so the legacy builder and Podman build it too.

# --- web: the SPA, as `make build-web` builds it --------------------------------------------------
FROM node:26.15.0-alpine3.25@sha256:86e5f875d14818ce8131f24a3e8936c20694140045b8f03b645e60534852424e AS web
WORKDIR /src/web
# Dependencies first, from the lockfile with install scripts off (web/.npmrc), so source changes reuse
# the layer.
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci --no-audit
COPY web/ ./
RUN npm run build

# --- server: crmd with the web app embedded --------------------------------------------------------
FROM golang:1.27.5-alpine3.25@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS server
# The version crmd reports (main.version); make image passes `git describe`.
ARG VERSION=dev
WORKDIR /src/server
ENV CGO_ENABLED=0 GOFLAGS=-mod=readonly GOTOOLCHAIN=local
COPY server/go.mod server/go.sum ./
RUN go mod download && go mod verify
COPY server/ ./
# Local builds of the web app stay out of the context (.dockerignore): only this one is embedded.
COPY --from=web /src/web/dist/ internal/webui/dist/
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/crmd ./cmd/crmd

# --- runtime: the binary alone --------------------------------------------------------------------
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=server /out/crmd /crmd
# nonroot (65532): the image's own unprivileged user.
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/crmd"]
CMD ["serve"]
