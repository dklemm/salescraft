# The browser end-to-end suite's runner (scripts/e2e.sh, make e2e; docs/proposals/design-system.md
# §3.9): Playwright's own image, whose browsers @playwright/test drives, so its version is
# @playwright/test's in web/package.json (scripts/deploy_test.sh checks they agree), pinned by digest.
# The build context is a tar of web/'s package files and e2e/ (scripts/e2e.sh), never a bind mount.
FROM mcr.microsoft.com/playwright:v1.66.0-noble@sha256:34fd38488e4367bb217f88795119f8f07eb2822ee8684d7f24d3430945319bbe

# The image's Node must be mise.toml's (web/.npmrc: engine-strict); scripts/e2e.sh passes it.
ARG NODE_VERSION
RUN test -n "$NODE_VERSION" && test "$(node --version)" = "v$NODE_VERSION" || \
	{ echo "the Playwright image has Node $(node --version), mise.toml pins $NODE_VERSION" >&2; exit 1; }

WORKDIR /web
RUN chown 1001:1001 /web
USER 1001:1001

# Dependencies from the lockfile only, install scripts off (web/.npmrc); a layer of their own, so a
# changed test does not install them again.
COPY --chown=1001:1001 package.json package-lock.json .npmrc ./
RUN npm ci --no-audit

COPY --chown=1001:1001 . .

ENTRYPOINT ["npx", "--no", "--", "playwright", "test", "--config", "e2e/playwright.config.ts"]
