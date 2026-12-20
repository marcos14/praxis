FROM golang:1.26-bookworm AS golang
FROM node:24-bookworm-slim
ARG CLAUDE_VERSION=2.1.330
ARG CODEX_VERSION=0.171.0
ARG PLAYWRIGHT_VERSION=1.58.2
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates python3 python3-venv curl tini && rm -rf /var/lib/apt/lists/*
RUN npm install -g @anthropic-ai/claude-code@${CLAUDE_VERSION} @openai/codex@${CODEX_VERSION} @playwright/test@${PLAYWRIGHT_VERSION}
ENV PLAYWRIGHT_BROWSERS_PATH=/opt/playwright
RUN playwright install --with-deps chromium && chmod -R a+rX /opt/playwright
# Web navigation tests (navegar): Xvnc is the virtual screen of the live view; the tool itself
# is delivered by the controller at /opt/praxis/navegador on every run.
RUN apt-get update && apt-get install -y --no-install-recommends tigervnc-standalone-server && rm -rf /var/lib/apt/lists/* \
 && printf '#!/bin/sh\n[ -f /opt/praxis/navegador/navegar.mjs ] || { echo "navegar: ferramenta nao entregue pelo controlador nesta execucao" >&2; exit 127; }\nexec node /opt/praxis/navegador/navegar.mjs "$@"\n' > /usr/local/bin/navegar \
 && chmod 755 /usr/local/bin/navegar
COPY --from=golang /usr/local/go /usr/local/go
ENV PATH=/usr/local/go/bin:$PATH HOME=/home/agent NODE_PATH=/usr/local/lib/node_modules
# Only for whoever runs the image by hand: the controller mounts its own adapter over this copy
# on every run (decision 87), so an image built before a change of the adapter needs no rebuild.
COPY deploy/adapter.mjs /opt/praxis/adapter.mjs
RUN usermod -l agent -d /home/agent node && mkdir -p /home/agent && chown 1000:1000 /home/agent
USER 1000:1000
WORKDIR /workspace
ENTRYPOINT ["node","/opt/praxis/adapter.mjs"]
