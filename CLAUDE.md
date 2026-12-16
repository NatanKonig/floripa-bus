# floripa-bus

Projeto de portfólio do Natan: registrar e analisar os dados em tempo real do
transporte público de Florianópolis, tornando público o histórico de
desempenho do sistema. Demonstra back-end, engenharia de dados, performance e
visualização 3D.

## Objetivo

O app oficial **Floripa no Ponto 2.0** (Consórcio Fênix / Mobilibus) mostra
a posição atual dos ônibus, mas não existe análise pública do histórico do
sistema. O foco do projeto **não** é ser mais um app de ônibus, e sim
**registrar o histórico de GPS 24/7 e analisá-lo**:

- **Viagens fantasmas** — viagens programadas que nunca rodaram
- **Pontualidade** por linha, horário e bairro ("boletim" público do sistema)
- **Bus bunching** — ônibus em comboio vs. buracos longos
- **ETA próprio** com histórico, medindo o erro contra o do app oficial
- **Equidade** — cruzar qualidade do serviço com renda por bairro (Censo IBGE) → ângulo jornalístico
- **Timelapse / mapa 3D** da ilha (encaixa no portfólio 3D do Natan, three.js)

Público-alvo: recrutadores e tech leads, e também a imprensa local (NSC, ND+),
para quem os dados precisam ser verificáveis e acompanhados de metodologia.

Stack: coletor em **Go** (feito, v1 local); Postgres + TimescaleDB + PostGIS;
deploy na Oracle Cloud 24/7 (próximo); análise em SQL/Go (Rust só com
benchmark que justifique); API (linguagem em aberto, D7) e front 3D em three.js.

**Arquitetura e decisões: `docs/ARCHITECTURE.md`.** Ler antes de mudar
estrutura; decisão nova entra lá (seção Decisões) antes do código. Padrão de
organização: camadas, `Run` lido como lista de passos nomeados, Makefile, PT-BR.

## O que JÁ TEMOS (feito nesta fase)

O app usa uma API JSON pública da Mobilibus, **sem chave de autenticação**
(situação em dez/2026). Base: `https://mobilibus.com/api/`.
**Florianópolis = `project_id` 332** (região metropolitana = 625).

Endpoints confirmados (todos com `?project_id=332`):

| Endpoint                                              | Retorna                                                                |
| ----------------------------------------------------- | ---------------------------------------------------------------------- |
| `GET /api/projects?charter=false`                   | 807 cidades do produto (acha o project_id)                             |
| `GET /api/routes?project_id=332`                    | 189 linhas (routeId, shortName, longName, type, color)                 |
| `GET /api/timetable?project_id=332&route_id=<id>`   | tabela + `timetable.trips[]` = sentidos (tripId por directionId)     |
| `GET /api/vehicles?project_id=332&trip_id=<tripId>` | **ônibus ao vivo daquele sentido** (`[]` se nenhum)           |
| `GET /api/trip-details?project_id=332&trip_id=<id>` | trajeto (`shape`, encoded polyline) + paradas em ordem (`stops[]`: stopId, name, lat, lng, `int` = s desde a partida) |
| `GET /api/alerts?project_id=332`                    | alertas/desvios (padrão GTFS: cause/effect/affectedEntities.routeIds; `activeFrom`/`activeTo` em epoch ms). Gravado a cada 5 min (D11) |

Não usados: `GET /api/stops` devolve 500 e `GET /api/stops-in-view` devolve 400
(parâmetros desconhecidos). Paradas e trajetos vêm do `trip-details` (D10).
Armadilha: no `trip-details`, `vehicles[].positionTime` vem com sufixo "Z" mas é
hora local. O coletor usa o `vehicles`, que manda só HH:MM:SS.

### Schema do veículo ao vivo (o dado-chave)

```json
{"vehicleId":"23357","positionTime":"17:45:17","lat":-27.60,"lng":-48.54,
 "percTravelled":6,"heading":140,"startTime":"17:40","delay":-26,"seq":2}
```

- `positionTime` = horário do GPS (HH:MM:SS) → permite medir a latência do feed
- `startTime` = horário programado de partida da viagem
- `delay` = **atraso em SEGUNDOS** (negativo = adiantado). Confirmado: capturamos
  um ônibus com delay 2093 (~35 min atrasado) e 2% do trajeto feito.
- `percTravelled` = % do trajeto; `heading` = graus (girar ícone/3D)
- `seq` = **próxima parada** do ônibus, na mesma numeração de `route_direction_stop` (gravado em `stop_sequence`)
- `delay` **não é confiável** (já veio −70 min com 99% do trajeto): a pontualidade é calculada por nós

Fatos medidos (dez/2026): ~2,4 mil+ paradas, 471 sentidos (tripIds), 10 calendários (`serviceId`
é calendário do sistema todo, não da linha), 41.746 partidas; partidas até
23:59 e chegadas até "25:00". 11 linhas têm 2 tripIds no mesmo sentido (variantes).
A API devolve **todas as versões** de tabela horária: o calendário vigente é, por
linha e família, o maior `valid_from` ≤ data (ARCHITECTURE.md §5.1).

## Coletor Go (`collector/`)

```bash
make up        # Postgres (TimescaleDB + PostGIS) via docker compose
make run       # coletor; aplica migrações no boot, carrega catálogo (~50 s) e coleta
make test      # go test -race; testes de banco usam floripa_bus_test (exige make up)
make lint      # golangci-lint (gofmt + goimports + regras em collector/.golangci.yml)
make psql      # console SQL do banco de desenvolvimento
make migration TITLE=create_something
make api       # API ao vivo em :8080 (só lê o banco; roda ao lado do coletor)
make web-data  # exporta o índice e cada dia completo para web/public/data
make web       # site (Astro, Node 22 via nvm) em http://localhost:4321, aberto na rede local
make web-build # site estático em web/dist
make web-test  # testes do front (vitest)
make deploy DEPLOY_HOST=usuario@vps  # produção: pull das imagens do GHCR e up (D18)
```

Camadas: `cmd/collector/main.go` (só monta) → `internal/scheduler` (núcleo:
fila de prioridade, workers, limitador global, gravação em lote) →
`internal/mobilibus` (cliente da API) e `internal/postgres` (GORM) →
`internal/domain` (tipos e regras puras, não importa ninguém). Config em
`internal/config` (env com defaults). Migrações em SQL (goose) em
`collector/migrations/`, embutidas no binário.

Convenções de código:
- Comentário **só** quando explica o porquê não óbvio. Sem comentário didático.
- **Sem abreviações** em nomes (`config`, `testCase`, `value`); exceções: `err`, `ctx`, `t`.
- Testes ao lado do código (`*_test.go`), de tabela, com `got`/`want`; auxiliares com `t.Helper()`.
- Comentários e docs em português; identificadores e commits em inglês.

### Protótipo (local, fora do git)

- `collector.py` — protótipo em Python, substituído pelo coletor Go. Fica só local.
- `data/` — amostras e coletas locais; nunca entram no git.

## Próximos passos (ordem sugerida)

1. **v1.1: pôr o coletor 24/7 na Oracle Cloud** (docker compose + healthchecks.io
   + backup diário). Cada hora parada é buraco no histórico que não volta.
2. Paradas e trajetos — feito (D10).
3. MVP publicável: viagens fantasmas + pontualidade, **com página de metodologia**.
4. ETA próprio + benchmark contra o oficial. Depois equidade (IBGE) e timelapse 3D.

## Cuidados (importante)

- API **não documentada**: usar baixo volume, polling educado (≥20 s por
  sentido), não redistribuir dados brutos e ter plano B se o acesso mudar.
- Contexto sensível de investigação da API fica em `CLAUDE.local.md` (fora do git).
- Caminho **oficial em paralelo**: pedido via LAI à Prefeitura de Florianópolis
  pedindo o GTFS e o feed de GPS — agora é possível fazer o pedido com precisão, citando project_id
  332 e o GTFS que alimenta o OpenTripPlanner deles.
- Diferença crítica para a credibilidade: "não rodou" ≠ "rodou com GPS desligado".
  Tratar isso antes de publicar número de viagem fantasma.
- "Floripa no Ponto" é marca de terceiro — o projeto é **não oficial e independente**.

## Regras de git (obrigatórias)

- Repositório **só local**: nunca adicionar remote nem fazer push sem pedido explícito.
- **Nenhum commit sem permissão explícita do Natan.** Propor a mensagem e esperar.
- Mensagens em **inglês**, Conventional Commits (`feat(collector): ...`, `chore: ...`).
- **Sem** trailer `Co-Authored-By` nem qualquer atribuição a IA.
- O repo vai ser público: nada de referência a projetos/empresas privadas, segredos ou dados coletados (`data/` é ignorado).
