# Exemplo de extensão por produto: build com -f deploy/runner-java.Dockerfile.
FROM orquestrador-runner:local
USER root
RUN apt-get update && apt-get install -y --no-install-recommends default-jdk maven && rm -rf /var/lib/apt/lists/*
USER 1000:1000
