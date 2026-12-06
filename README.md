# floripa-bus

Projeto independente e **não oficial** que registra 24/7 a posição dos ônibus
do transporte público de Florianópolis para analisar o histórico do sistema:
viagens programadas que não rodaram, pontualidade e intervalos entre ônibus.

A arquitetura e as decisões de projeto estão em [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).

## Rodando localmente

Requisitos: Docker e Go 1.27+.

```bash
make up      # sobe o Postgres (TimescaleDB + PostGIS)
make run     # roda o coletor (aplica as migrações no boot)
make psql    # console SQL
```

Desenvolvimento:

```bash
make test    # testes
make lint    # golangci-lint
make format  # formatação
make migration TITLE=create_something
```
