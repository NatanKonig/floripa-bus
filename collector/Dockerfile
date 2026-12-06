# Etapa 1: compila um binário estático (sem dependência de libc).
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /collector ./cmd/collector

# Etapa 2: imagem mínima, só com o binário, rodando como usuário sem privilégios.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /collector /collector
ENTRYPOINT ["/collector"]
