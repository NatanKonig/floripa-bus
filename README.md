<h1 align="center">🚌 floripa-bus</h1>

<p align="center">
  Os ônibus de Florianópolis ao vivo, e o histórico que nenhum app guarda.
</p>

<p align="center">
  <a href="https://floripabus.natan.cc"><b>Ver ao vivo</b></a> ·
  <a href="https://floripabus.natan.cc/explorar/">Acervo</a> ·
  <a href="https://floripabus.natan.cc/#metodo">Método</a> ·
  <a href="docs/ARCHITECTURE.md">Arquitetura</a>
</p>

<p align="center">
  <a href="https://github.com/NatanKonig/floripa-bus/actions/workflows/ci.yaml"><img src="https://github.com/NatanKonig/floripa-bus/actions/workflows/ci.yaml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/Go-1.27-007ec6" alt="Go 1.27">
  <img src="https://img.shields.io/badge/coletando-24%2F7-4c1" alt="coletando 24/7">
</p>

<p align="center">
  <img src="docs/mapa-ao-vivo.jpg" alt="Mapa 3D da ilha de Florianópolis com os ônibus ao vivo" width="900">
</p>

O app oficial mostra onde o ônibus está *agora*. O floripa-bus grava a posição
de todos eles, 24 horas por dia, desde 07/12/2026, e mostra como cada linha
rodou: viagens com GPS contra a tabela, intervalo entre ônibus e tempo de viagem.

## Por que existe

Não existe histórico público do sistema. Sem histórico não dá para responder
perguntas simples: as viagens da tabela rodaram? De quanto em quanto tempo o
ônibus passa, de verdade?

## O que é medido

Ao abrir uma linha, o site mostra os ônibus dela agora e como ela rodou hoje,
hora a hora, comparada com a mediana dos dias do mesmo tipo (útil, sábado,
domingo) com coleta completa nas 24 horas.

<p align="center">
  <img src="docs/linha-aberta.jpg" alt="Linha 330 aberta: trajeto, ônibus circulando e gráfico por hora" width="900">
</p>

| Medida | Como |
|---|---|
| Viagens com GPS | partidas da tabela vigente com GPS em ≥ 30% do trajeto |
| Intervalo entre ônibus | mediana entre passagens pelo meio do trajeto, no mesmo sentido |
| Tempo de viagem | de 5% a 95% do trajeto, pela hora de saída |

## Limitações

- Viagem sem GPS **não** quer dizer viagem que não rodou: o aparelho do ônibus pode estar desligado.
- O atraso informado pelo próprio sistema não é confiável; a pontualidade é calculada aqui.
- Os dados brutos não são redistribuídos.

## Como funciona

**Coletor em Go** → **Postgres + TimescaleDB + PostGIS** → **API em Go** → **site em Astro, MapLibre e deck.gl**

Detalhes e decisões em [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).

## Rodando localmente

Requisitos: Docker, Go 1.27+ e Node 22.

```bash
make up    # Postgres (TimescaleDB + PostGIS)
make run   # coletor: aplica as migrações e começa a gravar
make api   # API ao vivo em :8080
make web   # site em http://localhost:4321
```

Desenvolvimento:

```bash
make test      # testes do coletor e da API (os de banco exigem make up)
make web-test  # testes do site
make lint      # golangci-lint
make migration TITLE=create_something
```

---

Projeto independente e não oficial, sem vínculo com a Prefeitura, o consórcio
ou o aplicativo oficial.
