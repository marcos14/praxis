FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY deploy/embed.go deploy/adapter.mjs ./deploy/
COPY deploy/robo ./deploy/robo
COPY deploy/navegador ./deploy/navegador
COPY deploy/leitor ./deploy/leitor
COPY internal ./internal
COPY web ./web
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/praxis ./cmd/praxis
FROM docker:29-cli
RUN apk add --no-cache git ca-certificates
COPY --from=build /out/praxis /usr/local/bin/praxis
ENV PRAXIS_DATA_DIR=/data PRAXIS_ADDR=0.0.0.0:8095
EXPOSE 8095
ENTRYPOINT ["praxis"]
