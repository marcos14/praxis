FROM orquestrador-runner:local
USER root
COPY test/fake-cli.mjs /opt/orchestrator/fake-cli.mjs
RUN rm -f /usr/local/bin/claude /usr/local/bin/codex && chmod 755 /opt/orchestrator/fake-cli.mjs && ln -s /opt/orchestrator/fake-cli.mjs /usr/local/bin/claude && ln -s /opt/orchestrator/fake-cli.mjs /usr/local/bin/codex
USER 1000:1000
