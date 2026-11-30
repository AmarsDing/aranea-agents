FROM node:24.11.1-slim

# Build-time mirror overrides. Empty values use the distribution/upstream defaults.
ARG APT_MIRROR=""
ARG NPM_REGISTRY="https://registry.npmjs.org"

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    HOME=/tmp/sandbox-home \
    TMPDIR=/tmp \
    XDG_CACHE_HOME=/tmp/sandbox-cache \
    PLAYWRIGHT_BROWSERS_PATH=/opt/playwright-browsers \
    PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 \
    NPM_CONFIG_UPDATE_NOTIFIER=false \
    NPM_CONFIG_AUDIT=false \
    NPM_CONFIG_FUND=false

# The slim base uses HTTP APT sources and does not yet trust HTTPS mirrors.
# Bootstrap the CA bundle before applying an optional HTTPS APT mirror.
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates \
 && rm -rf /var/lib/apt/lists/*

RUN if [ -n "$APT_MIRROR" ]; then \
      if [ -f /etc/apt/sources.list.d/debian.sources ]; then \
        sed -i "s|http://deb.debian.org|$APT_MIRROR|g" /etc/apt/sources.list.d/debian.sources; \
      elif [ -f /etc/apt/sources.list ]; then \
        sed -i "s|http://deb.debian.org|$APT_MIRROR|g" /etc/apt/sources.list; \
      fi; \
    fi \
 && apt-get update \
 && apt-get install -y --no-install-recommends python3 \
 && rm -rf /var/lib/apt/lists/*

WORKDIR /opt/aranea
COPY package.json package-lock.json ./
# playwright-core's install script is intentionally disabled; its pinned CLI then
# installs Chromium and the browser runtime libraries during the image build only.
RUN NPM_REGISTRY_EFFECTIVE="${NPM_REGISTRY:-https://registry.npmjs.org}" \
 && npm ci --omit=dev --ignore-scripts --no-audit --no-fund --registry="$NPM_REGISTRY_EFFECTIVE" \
 && node /opt/aranea/node_modules/playwright-core/cli.js install --with-deps chromium \
 && rm -rf /var/lib/apt/lists/* "$HOME/.npm"

COPY run-qa.mjs /opt/aranea/run-qa.mjs

# The engine supplies --read-only, a tmpfs at /tmp, and a writable artifact
# volume at /workspace/out. All mutable HOME/cache/temp paths therefore stay on
# that tmpfs, while the browser installation under /opt remains read-only.
# The official Node image already provides uid/gid 1000 as node/node. Rename it
# instead of attempting to create a second account with the same numeric IDs.
RUN groupmod -n sandbox node \
 && usermod -l sandbox -d /tmp/sandbox-home -s /bin/bash node \
 && mkdir -p /tmp/sandbox-home /tmp/sandbox-cache /workspace/out \
 && chown -R sandbox:sandbox /tmp/sandbox-home /tmp/sandbox-cache /workspace

USER sandbox
WORKDIR /tmp
CMD ["node", "/opt/aranea/run-qa.mjs"]
