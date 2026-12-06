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

Stack pretendida: coletor em **Go** (performance/resiliência) na Oracle Cloud
24/7; análise/map-matching em Go ou Rust (benchmark vs. Python); Postgres +
PostGIS/TimescaleDB; API em FastAPI + WebSocket; front 3D em three.js.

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
| `GET /api/alerts?project_id=332`                    | alertas/desvios (padrão GTFS: cause/effect/affectedEntities.routeIds) |

NÃO resolvido: `GET /api/stops-in-view` devolve 400 "Invalid coordinates" — o
nome dos parâmetros da bounding box não foi descoberto. **Plano B: pegar as
paradas do OpenStreetMap** (as linhas de Floripa já estão mapeadas lá como
relations; usar Overpass API). O planejador de viagem do app roda sobre
OpenTripPlanner.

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

### Protótipo (local, fora do git)

- `collector.py` — protótipo em Python que validou a API (volta sequencial,
  ~4–5 min por ciclo). Fica só local (`.gitignore`) até o coletor Go substituí-lo.
- `data/` — amostras e coletas locais; nunca entram no git.

## Próximos passos (ordem sugerida)

1. **Pôr o coletor 24/7 na Oracle Cloud** com health-check e alerta se cair —
   cada hora parada é buraco no histórico que não volta. Banco é o único
   armazenamento (sem bruto paralelo; ver D2 em `docs/ARCHITECTURE.md`).
2. Programado: não é preciso scraping do site do Fênix. O `timetable` já traz as
   partidas programadas por tipo de dia (`services[].departures[].dep/arr`),
   e `vehicle.startTime` casa com `dep`. Ver D8 em `docs/ARCHITECTURE.md`.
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
