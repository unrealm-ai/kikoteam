FROM --platform=$BUILDPLATFORM golang:1.27.2-bookworm AS go-base
ARG TARGETOS
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH

FROM go-base AS go-build
WORKDIR /src/agent-engine
COPY agent-engine/go.mod agent-engine/go.sum ./
COPY contracts /src/contracts
COPY shared/localcodex /src/shared/localcodex
RUN go mod download
COPY agent-engine/cmd ./cmd
COPY agent-engine/internal ./internal
RUN go build -trimpath -o /out/agent-engine ./cmd/agent-engine

FROM go-base AS runner-build
WORKDIR /src/sandbox-runner
COPY contracts/environment /src/contracts/environment
COPY sandbox-runner/go.mod ./
COPY sandbox-runner/cmd ./cmd
COPY sandbox-runner/internal ./internal
RUN go build -trimpath -o /out/sandbox-runner ./cmd/sandbox-runner

FROM node:24.18.1-trixie-slim AS node-build
RUN apt-get update && apt-get install -y --no-install-recommends build-essential python3 \
    && rm -rf /var/lib/apt/lists/*
ENV npm_config_nodedir=/usr/local
WORKDIR /src/agent-engine
COPY agent-engine/package*.json ./
RUN npm ci --omit=dev --no-audit --no-fund
WORKDIR /src/sandbox-runner/builtin-mcp
COPY sandbox-runner/builtin-mcp/package*.json ./
RUN npm ci --no-audit --no-fund && npm rebuild node-pty
COPY sandbox-runner/builtin-mcp/ ./
COPY contracts/mcp/bash_*.json contracts/mcp/apply_patch.json /src/contracts/mcp/
COPY agent-engine/internal/builtin/catalog.json /tmp/expected-builtin-catalog.json
RUN npm run build && node dist/catalog.js --all >/tmp/generated-builtin-catalog.json && \
    node -e "const f=require('node:fs'); if(!f.readFileSync('/tmp/generated-builtin-catalog.json').equals(f.readFileSync('/tmp/expected-builtin-catalog.json'))) process.exit(1)" && \
    npm prune --omit=dev --no-audit --no-fund

FROM node:24.18.1-trixie-slim AS sandbox
RUN apt-get update && apt-get install -y --no-install-recommends \
    bash ca-certificates fd-find ffmpeg git procps python3 ripgrep \
    python3-openpyxl python3-pandas python3-lxml python3-pil python3-venv \
    libreoffice-calc libreoffice-impress poppler-utils fonts-noto-cjk \
    && ln -s /usr/bin/fdfind /usr/local/bin/fd \
    && rm -rf /var/lib/apt/lists/*
RUN python3 -m venv --system-site-packages /opt/office && \
    /opt/office/bin/pip install --no-cache-dir 'markitdown[pptx]==0.1.4'
# Updating the CX version should not rebuild the common OS and office layers.
ENV PATH=/opt/office/bin:$PATH \
    NODE_PATH=/opt/kikoteam/agent-engine/node_modules \
    KIKO_REPO_ROOT=/opt/kikoteam \
    KIKO_STORAGE_LOCAL_ROOT=/mnt/kikoteam \
    KIKO_CONTEXT_ROOT=/mnt/context \
    KIKO_RUNTIME_TEMP_ROOT=/var/tmp/kikoteam/temp
RUN install -d -o node -g node /mnt/kikoteam \
    && install -d -m 1777 /mnt/context /var/tmp/kikoteam/temp
WORKDIR /opt/kikoteam
COPY --from=runner-build /out/sandbox-runner ./sandbox-runner/bin/sandbox-runner
COPY --from=node-build /src/agent-engine/node_modules ./agent-engine/node_modules
WORKDIR /opt/kikoteam/sandbox-runner/builtin-mcp
COPY --from=node-build /src/sandbox-runner/builtin-mcp/package.json ./
COPY --from=node-build /src/sandbox-runner/builtin-mcp/dist ./dist
COPY --from=node-build /src/sandbox-runner/builtin-mcp/vendor/pi-tools/lib ./vendor/pi-tools/lib
COPY --from=node-build /src/sandbox-runner/builtin-mcp/vendor/pi-tools/LICENSE ./vendor/pi-tools/LICENSE
COPY --from=node-build /src/sandbox-runner/builtin-mcp/node_modules ./node_modules
WORKDIR /opt/kikoteam
USER node
ENTRYPOINT ["/opt/kikoteam/sandbox-runner/bin/sandbox-runner"]

FROM sandbox AS process-engine
USER root
ARG KIKO_CODEX_CLI_VERSION=0.175.0
RUN npm install --global --no-audit --no-fund "@openai/codex@$KIKO_CODEX_CLI_VERSION" \
    && test "$(codex --version)" = "codex-cli $KIKO_CODEX_CLI_VERSION" \
    && npm cache clean --force
COPY --from=go-build /out/agent-engine ./agent-engine/bin/agent-engine
COPY agent-engine/scripts/pi.sh agent-engine/scripts/with-codex.sh agent-engine/scripts/codex-app-server.toml ./agent-engine/scripts/
COPY agent-engine/extensions/capability-policy.mjs agent-engine/extensions/human-tools.mjs agent-engine/extensions/turn-mcp-transport.mjs agent-engine/extensions/chat-context.mjs agent-engine/extensions/chat-compaction.mjs ./agent-engine/extensions/
COPY agent-engine/internal/harness/tool-boundary.json ./agent-engine/internal/harness/
COPY contracts/mcp/*.json ./contracts/mcp/
# Fail the build if a required chat extension or prompt asset cannot load.
RUN node --input-type=module -e "await import('file:///opt/kikoteam/agent-engine/extensions/human-tools.mjs')"
USER node
ENTRYPOINT ["/bin/bash", "/opt/kikoteam/agent-engine/scripts/with-codex.sh"]

# Default published Engine image supports both KIKO_SANDBOX_MODE=process
# (default) and KIKO_SANDBOX_MODE=podman (nested rootless Podman inside the
# Engine container with overlay storage on a persistent volume).
FROM process-engine AS agent-engine
USER root
ARG ENGINE_UID=1000
ARG ENGINE_GID=1000
RUN apt-get update && apt-get install -y --no-install-recommends \
    podman uidmap libcap2-bin slirp4netns passt fuse-overlayfs crun iptables \
    && rm -rf /var/lib/apt/lists/* \
    && chmod u-s /usr/bin/newuidmap /usr/bin/newgidmap \
    && setcap cap_setuid=ep /usr/bin/newuidmap \
    && setcap cap_setgid=ep /usr/bin/newgidmap
RUN if [ "$ENGINE_GID" != 1000 ]; then groupmod -o -g "$ENGINE_GID" node; fi \
    && if [ "$ENGINE_UID" != 1000 ] || [ "$ENGINE_GID" != 1000 ]; then usermod -o -u "$ENGINE_UID" -g "$ENGINE_GID" node; fi \
    && echo 'node:100000:65536' > /etc/subuid \
    && echo 'node:100000:65536' > /etc/subgid \
    && install -d -o node -g node -m 0755 /home/node \
    && install -d -o node -g node -m 0700 /mnt/kikoteam \
    && install -d -o node -g node -m 0711 /var/lib/kiko-podman /var/lib/kiko-podman/containers /var/lib/kiko-podman/containers/storage
COPY deploy/local/podman-containers.conf /etc/containers/containers.conf.d/90-kiko.conf
ENV HOME=/home/node \
    XDG_RUNTIME_DIR=/tmp/kiko-podman \
    XDG_DATA_HOME=/var/lib/kiko-podman
USER node
ENTRYPOINT ["/bin/bash", "/opt/kikoteam/agent-engine/scripts/with-codex.sh"]
