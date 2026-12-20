FROM praxis-runner:local
USER root
COPY test/fake-cli.mjs /opt/praxis/fake-cli.mjs
# The adapter of this tree, for runs by hand: the controller mounts its own over it (decision 87).
COPY deploy/adapter.mjs /opt/praxis/adapter.mjs
# A Windows checkout may bring CRLF line endings, which break the shebang line.
RUN sed -i 's/\r$//' /opt/praxis/fake-cli.mjs && rm -f /usr/local/bin/claude /usr/local/bin/codex && chmod 755 /opt/praxis/fake-cli.mjs && ln -s /opt/praxis/fake-cli.mjs /usr/local/bin/claude && ln -s /opt/praxis/fake-cli.mjs /usr/local/bin/codex
USER 1000:1000
