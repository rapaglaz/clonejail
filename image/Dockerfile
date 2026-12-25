# Image of the VMs: Node.js, pnpm, Bun, Git and the VS Code server. It holds no credentials and no
# configuration of the host.
ARG NODE_IMAGE=docker.io/library/node:26-trixie-slim
FROM ${NODE_IMAGE}

# nftables: guard.sh closes private networks while dependencies are downloaded.
# libatomic1: Node.js 26 links it and the slim image does not have it on every architecture.
# python3, make, g++: native modules are compiled in the VM, because their install scripts cannot
# download a binary without a network.
RUN apt-get update -qq \
    && apt-get install -y -qq --no-install-recommends \
        ca-certificates curl g++ git less libatomic1 make nftables procps python3 >/dev/null \
    && rm -rf /var/lib/apt/lists/*
RUN npm install --global --no-fund --no-audit pnpm@latest bun@latest \
    && pnpm --version && bun --version
RUN arch="$(dpkg --print-architecture)"; \
    if [ "$arch" = amd64 ]; then arch=x64; fi; \
    curl -fsSL "https://update.code.visualstudio.com/latest/cli-linux-${arch}/stable" \
        | tar -xz -C /usr/local/bin \
    && code --version

# The mode is set here, because the umask of clonejail makes the files private to their owner
COPY --chmod=755 bridge.js fetch.sh guard.sh probe.js start.sh /opt/clonejail/
RUN install -m 644 /dev/null /opt/clonejail/bunfig.toml
RUN install -d -o node -g node /work /run/clonejail
USER node

# The VM that runs untrusted code has no network, so the server must already be in the image
RUN code serve-web --host 127.0.0.1 --port 8000 --without-connection-token \
        --accept-server-license-terms --disable-telemetry >/tmp/serve.log 2>&1 & \
    status=000; \
    for _ in $(seq 1 90); do \
        status="$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8000/ || true)"; \
        if [ "$status" = 200 ]; then break; fi; \
        sleep 1; \
    done; \
    if [ "$status" != 200 ]; then cat /tmp/serve.log; exit 1; fi; \
    rm -f /tmp/serve.log /home/node/.vscode-server/extensions/extensions.json

# The server reads its own settings here. Those of a user are in the browser, and a private window forgets them.
COPY --chown=node:node settings.json /home/node/.vscode-server/data/Machine/settings.json
# Shortcuts have no such file, so an extension without code adds them. The server finds it only when it makes the list
# of extensions itself, so the empty list of the first start is removed above.
COPY --chown=node:node keybindings.json /home/node/.vscode-server/extensions/clonejail.keybindings-1.0.0/package.json

# A .pnpmfile.mjs runs even with --ignore-scripts, and a repository can pin another pnpm to download.
# Environment variables take precedence over the pnpm-workspace.yaml of the repository.
# npm_config_nodedir: node-gyp would download the headers of Node.js, the image has them.
# npm_config_node_gyp: Bun would download node-gyp, npm brings it.
ENV pnpm_config_ignore_pnpmfile=true \
    npm_config_nodedir=/usr/local \
    npm_config_node_gyp=/usr/local/lib/node_modules/npm/node_modules/node-gyp/bin/node-gyp.js \
    pnpm_config_pm_on_fail=ignore \
    NX_NO_CLOUD=true \
    NG_CLI_ANALYTICS=false
WORKDIR /work
