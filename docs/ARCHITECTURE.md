# Arquitetura — floripa-bus

> Documento vivo. Toda decisão estrutural entra aqui **antes** do código, na
> seção [Decisões](#decisões) (formato ADR curto: contexto → decisão → consequência).

## 1. O problema, em números

| Fato medido (06/12/2026)                                  | Consequência                                           |
| --------------------------------------------------------- | ------------------------------------------------------- |
| Não existe endpoint "todos os ônibus"                   | `vehicles` exige `trip_id` (400 sem ele)            |
| 189 linhas, **471 sentidos** (tripIds) = **471 requisições** por volta | custo escala com **sentidos**, não com ônibus   |
| ~0,45 s por requisição                                  | volta sequencial ≈ 4–5 min (o `collector.py`)       |
| Polling educado: orçamento de **~4 req/s**         | 471 sentidos a cada 30 s (16 req/s) **não cabe** |

Conclusão: a cidade inteira não cabe em 30 s com força bruta. O coletor precisa
**escolher o que perguntar**: sentido com ônibus rodando é consultado com
frequência e sentido vazio vai espaçando. Esse agendador é o núcleo do sistema.

Volume esperado: ~500 ônibus no pico × 1 ponto/30 s ≈ **~1 M pontos/dia**,
~350 M/ano. Para Postgres + TimescaleDB com compressão, isso é pequeno (GBs, não TBs).

## 2. Visão geral

```mermaid
flowchart LR
    M[(API Mobilibus)] -->|HTTP, ≤4 req/s| C[collector · Go]
    C -->|batch insert| DB[(Postgres<br/>TimescaleDB + PostGIS)]
    C -->|ping a cada ciclo| HC[healthchecks.io<br/>alerta por e-mail]
    DB --> A[análises · fase 3]
    A --> API[API + front 3D · fase 4]
```

Três princípios que guiam tudo:

1. **Um armazenamento só: o banco.** A API devolve poucos campos (9) e
   guardamos todos, então não há "bruto" a reprocessar. Queda curta do banco é
   coberta por buffer em memória. Corrupção é coberta por backup diário (ver D2).
2. **Registrar a pergunta, não só a resposta.** Para afirmar "a viagem não
   rodou", precisamos provar que *perguntamos* e a API respondeu vazio. "Nosso
   coletor estava fora" é outra coisa. Por isso cada requisição vira uma linha
   em `poll` (ver §5). É isso que torna os números verificáveis.
3. **Fazer uma coisa por vez, na ordem em que o dado se perde.** Coletar
   primeiro (o passado não volta), analisar depois (o banco guarda).

## 3. Componentes e fases

| Fase | Componente                                             | Linguagem          | Status             |
| ---- | ------------------------------------------------------ | ------------------ | ------------------ |
| 1    | `collector/`: coleta 24/7                            | Go                 | **feito (v1, local)** |
| 1    | Deploy Oracle + alerta                                 | Docker             | **próximo (v1.1)**           |
| 1    | Programado: partidas por sentido (vem no `timetable`) | Go                | **feito (v1, local)**            |
| 2    | Paradas e trajetos (`trip-details` da API)            | Go                 | **feito (local)**  |
| 3    | Análises: viagens, fantasmas, pontualidade, bunching  | SQL + Go           | depois             |
| 4    | API pública + front three.js                          | a decidir (ver D7) | depois             |

`collector.py` foi o **protótipo** que validou a API; o coletor Go o substituiu.

## 4. O coletor (fase 1)

### 4.1 Fluxo

```mermaid
sequenceDiagram
    participant Cat as catalog (1×/dia)
    participant Sch as scheduler
    participant W as workers (N)
    participant API as Mobilibus
    participant DB as postgres

    Cat->>API: routes + timetable de cada linha
    Cat->>DB: linhas, sentidos e tabelas horárias novas (só insere)
    Cat->>Sch: lista de sentidos (trip_id)
    loop sempre
        Sch->>Sch: pega o sentido com próxima consulta mais antiga
        Sch->>W: (respeitando limite global de req/s)
        W->>API: GET vehicles?trip_id=
        W->>DB: poll (sempre, mesmo vazio) + posições, em lote
        W->>Sch: devolve "achei N ônibus" → define próxima consulta
    end
```

### 4.2 Agendamento adaptativo

Cada sentido tem `next_poll_at` e `empty_streak`. Uma **fila de prioridade**
(`container/heap` da stdlib) entrega sempre o sentido mais "atrasado". Um
**limitador global** (token bucket) garante o teto de req/s.

| Resultado da consulta       | Próxima consulta em                       |
| --------------------------- | ------------------------------------------ |
| ≥ 1 ônibus                | 20 s (`ACTIVE_INTERVAL`)                 |
| vazio (1ª, 2ª, 3ª… vez) | 60 s → 120 s → 300 s (teto `IDLE_MAX`) |
| erro HTTP / timeout         | backoff igual ao vazio + log de erro       |

Propriedade importante: se o orçamento não der conta (pico), **ninguém é
abandonado**. A fila só anda mais devagar e todos atrasam por igual. O
intervalo *efetivo* é métrica exportada. Assim sabemos a resolução real de cada hora.

Melhoria planejada (fase 2): usar a tabela horária para "acordar" um sentido
vazio quando há partida programada nos próximos minutos.

### 4.3 Detalhes que viram bug se ignorados

- **`positionTime` só tem hora (`HH:MM:SS`).** A data vem do `fetched_at` no
  fuso `America/Sao_Paulo`. Se a hora do GPS ficar "no futuro" mais de 12 h
  em relação à coleta, o ponto é do dia anterior (virada da meia-noite). Isso
  fica numa função pura, com teste de tabela.
- **Duplicatas.** O GPS não atualiza a cada consulta, então o mesmo ponto chega
  várias vezes. Quem resolve é a chave única `(vehicle_id, position_at)` com
  `ON CONFLICT DO NOTHING`. A taxa de duplicatas também diz se estamos
  consultando rápido demais.
- **Banco fora não pode derrubar a coleta.** Os lotes que falham ficam num
  buffer em memória com limite (~30 min de dados) e são regravados quando o
  banco volta. Se o buffer encher, os mais antigos são descartados com log, e o
  alerta já terá disparado bem antes disso.
- **Desligamento limpo.** `SIGTERM` (deploy, reboot) cancela o `context`, os
  workers terminam a requisição em curso e o lote pendente é gravado.

## 5. Banco de dados

Postgres + **TimescaleDB** (séries temporais: particiona por tempo, comprime,
agrega) + **PostGIS** (geometria: distância a parada, map-matching).
Tudo em `timestamptz` (UTC por dentro). O fuso local só entra na apresentação.

Convenções: nomes por extenso e sem abreviação, tabela no
singular, migração com `up` **e** `down` de verdade e uma mudança lógica por migração.

```mermaid
erDiagram
    route ||--o{ route_direction : "tem sentidos"
    route_direction ||--o{ poll : "foi consultado"
    route_direction ||--o{ vehicle_position : "posições"
    route ||--o{ scheduled_departure : "partidas por sentido"
    service ||--o{ scheduled_departure : "calendário"
    route_direction ||--o{ route_direction_stop : "paradas em ordem"
    stop ||--o{ route_direction_stop : "visitada por"

    route {
        bigint route_id PK "id Mobilibus"
        text short_name "ex: 138"
        text long_name
        text color
        timestamptz updated_at
    }
    route_direction {
        bigint trip_id PK "na API, 'trip' = sentido ou variante dele"
        bigint route_id FK
        smallint direction_id
        text headsign
        geography shape "LineString do trajeto"
        timestamptz updated_at
    }
    stop {
        bigint stop_id PK "id Mobilibus"
        text name
        geography location "Point 4326"
        timestamptz updated_at
    }
    route_direction_stop {
        bigint trip_id PK,FK
        smallint stop_sequence PK "1 = primeira parada"
        bigint stop_id PK,FK
        interval scheduled_offset "tempo programado desde a partida"
        timestamptz first_seen_at
        timestamptz last_seen_at
    }
    service {
        bigint service_id PK "calendário do sistema todo; novo a cada versão"
        text description "ex: Dias Úteis - Convencional (23-11-2026)"
        boolean[] weekdays "7 posições, domingo primeiro"
        date valid_from "extraído da descrição; null se não parsear"
        timestamptz first_seen_at
    }
    scheduled_departure {
        bigint route_id PK,FK
        smallint direction_id PK
        bigint service_id PK,FK
        interval departure_time PK "dep; pode passar de 24h"
        interval arrival_time "arr"
        boolean wheelchair_accessible "wa"
        timestamptz first_seen_at
        timestamptz last_seen_at "atualizado a cada recarga do catálogo"
    }
    poll {
        timestamptz polled_at "hypertable"
        bigint trip_id
        smallint http_status
        smallint vehicle_count
        integer latency_ms
    }
    vehicle_position {
        timestamptz position_at "hypertable"
        text vehicle_id
        bigint trip_id
        bigint route_id "desnormalizado para consulta"
        geography location "Point 4326"
        smallint heading
        integer delay_seconds
        smallint percent_travelled
        interval scheduled_start "startTime da viagem"
        smallint stop_sequence "seq: posição na sequência de paradas"
        timestamptz fetched_at
    }
```

- `vehicle_position`: hypertable por `position_at`, `UNIQUE (vehicle_id, position_at)`,
  compressão após 7 dias.
- `poll`: hypertable por `polled_at`, ~300 k linhas/dia, comprime muito bem
  (quase tudo é `vehicle_count = 0`).
- `service` / `scheduled_departure`: o **programado**. `service` é um
  **calendário do sistema todo**: existem só 10, compartilhados por todas as
  linhas (medido em 06/12/2026). Tabela horária nova = calendário novo, então
  nada é sobrescrito e o histórico se preserva sozinho. As partidas pertencem
  ao **sentido** (`route_id`, `direction_id`), não ao `trip_id`: 11 linhas têm
  2 trips (variantes) no mesmo sentido. `last_seen_at` revela partidas
  removidas sem troca de calendário. Volume: ~42 mil partidas.
- Horários programados são `interval`, não `time`: a API usa horas ≥ 24
  (432 partidas, até "25:xx") para a madrugada do mesmo dia de operação.
- **Ligação realizado ↔ programado:** `vehicle_position.scheduled_start` (o
  `startTime` da API) = `scheduled_departure.departure_time` do mesmo sentido
  (via `route_direction`) no calendário vigente naquele dia. Partida programada sem nenhuma posição correspondente, num
  período em que o `poll` prova que estávamos consultando, é candidata a viagem fantasma.
- Fase 2 acrescenta `stop` e o trajeto da linha (OSM). Fase 3 acrescenta
  agregados contínuos (pontualidade por linha/hora).

Backup: `pg_dump` diário para o Object Storage da Oracle (free tier).

## 6. Organização do código Go

Camadas clássicas de um backend (como num projeto FastAPI bem organizado), com os nomes que a comunidade Go usa:

```
collector/
├── go.mod                       ≈ pyproject.toml
├── cmd/collector/main.go        ≈ app/main.py: só monta as peças e liga
├── internal/                    (o compilador proíbe import de fora do módulo)
│   ├── config/                  ≈ core/settings: env com defaults que funcionam
│   ├── domain/                  ≈ entities: Route, Direction, VehiclePosition, erros
│   ├── mobilibus/               ≈ core/http_client + schemas: cliente e DTOs da API externa
│   ├── scheduler/               ≈ services: o caso de uso (agendamento adaptativo)
│   └── postgres/                ≈ repositories: só acesso a dados
└── migrations/                  ≈ migrations/versions (goose, .sql up/down)
```

Fluxo de dependência (router → service → repository → banco):
**`main` → `scheduler` → interfaces → `mobilibus` / `postgres`**.
O `domain` não importa ninguém.

### Dicionário Python → Go (o que muda de verdade)

| Num backend Python/FastAPI                                 | No floripa-bus (Go)                                                                         |
| ---------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| classe de serviço com `run()` e passos `_privados()` | `type Service struct` com `Run(ctx)` e métodos minúsculos (minúsculo = privado)      |
| repositórios via `Depends()` / container de DI          | **interface pequena definida por quem usa** + injeção no construtor em `main`     |
| exceção customizada com `code`/`message`, `raise`  | erro é **valor de retorno**: `if err != nil { return fmt.Errorf("...: %w", err) }` |
| `except NotFoundError`                                   | `errors.Is(err, domain.ErrNotFound)` / `errors.As`                                      |
| Pydantic com alias camelCase                             | `struct` com tags `json:"vehicleId"`                                                    |
| settings lidos do env com default                        | `os.Getenv` + default, validado no boot                                                   |
| `async` / threads                                        | goroutines + channels; `context.Context` para cancelar tudo                               |
| `logging`                                                | `log/slog` (stdlib), JSON estruturado                                                     |
| black + ruff                                               | `gofmt` (não se discute) + `golangci-lint` com regras estritas                         |
| pytest + fixtures                                          | `go test`, testes de tabela, `httptest` para simular a Mobilibus                        |
| alembic                                                    | goose (`-- +goose Up` / `-- +goose Down` no mesmo `.sql`)                             |
| poetry                                                     | `go mod` (stdlib; zero ferramenta extra)                                                  |

Como um serviço deve ficar (o `Run` lê como lista de passos):

```go
// Run executa o ciclo de vida do coletor até o ctx ser cancelado.
func (s *Service) Run(ctx context.Context) error {
    if err := s.loadCatalog(ctx); err != nil {
        return fmt.Errorf("carregar catálogo: %w", err)
    }
    s.startWorkers(ctx)
    return s.dispatchUntilDone(ctx)
}
```

Dependências externas (poucas, todas padrão de mercado): `gorm` (ORM, sobre o
driver pgx), `pressly/goose` (migrações), `golang.org/x/time/rate` (limitador). O resto é stdlib.

### Padrões de repositório

- `Makefile` na raiz: `make up / down / log / test / lint / format / migrate / migration TITLE=...`.
- `docker-compose.yaml`: `postgres` (imagem `timescale/timescaledb-ha`, que já traz PostGIS) + `collector`.
- CI (GitHub Actions): `gofmt`, `golangci-lint` e `go test -race` em todo PR.
- Conventional Commits (`feat(collector): ...`), template de PR em português.
- Comentários e docs em **português**. Identificadores e commits em inglês.

## 7. Operação

- **Onde:** VM ARM da Oracle Cloud (free tier: 4 OCPU / 24 GB). O binário Go
  cross-compila para ARM com uma variável (`GOARCH=arm64`).
- **Como:** `docker compose` com `restart: unless-stopped` (processo morreu → sobe de novo).
- **Alerta:** o coletor pinga o healthchecks.io a cada minuto, mas só se
  consultas estão dando certo. Se o ping parar por 5 min, chega e-mail. É um
  "dead man's switch" que pega processo travado, API bloqueando e VM fora do ar.
  Um endpoint `/healthz` próprio seria redundante.
- **Métricas mínimas (log estruturado a cada minuto):** req/s, intervalo
  efetivo, sentidos ativos, erros por status e % de duplicatas.

## Decisões

**D1. Go para o coletor.** Coleta é 99% esperar rede com concorrência
controlada, e é para isso que Go existe: goroutines, um binário estático e
cross-compile para ARM. Rust fica para gargalo real de CPU (map-matching em
meses de histórico), se aparecer e com benchmark.

**D2. O banco é o único armazenamento.** Considerado e **descartado**: gravar
toda resposta num arquivo bruto append-only, com comando de `replay`. Os riscos
que isso cobriria já estão cobertos de outro jeito: perder campo no parsing
(guardamos os 9), mudança de schema (migração), queda do banco (buffer +
alerta) e corrupção (backup diário). Reabrir se a API passar a devolver
payloads ricos que não caibam no schema.

**D3. Postgres + TimescaleDB + PostGIS.** O volume (~1 M linhas/dia) cabe com
folga. SQL é a língua da análise e da imprensa-dados. Alternativa descartada
por ora: só Parquet + DuckDB (ótimo para análise, mas não serve a API ao vivo).

**D4. Polling adaptativo com fila de prioridade + limite global.** A força
bruta não cabe no orçamento educado (§1). A degradação no pico é justa
e mensurável.

**D5. Registrar toda consulta (`poll`), inclusive as vazias.** Sem isso não dá
para distinguir "viagem não rodou" de "coletor fora" ou "GPS desligado".

**D6. Monorepo, um diretório por componente** (`collector/`, depois `api/`,
`web/`), cada um com seu toolchain.

**D7. Linguagem da API: em aberto até a fase 4.** O padrão sugerido é Go (stdlib
`net/http` já faz roteamento), para consolidar o aprendizado. A alternativa é
FastAPI, framework que já domino. Decidir quando chegar lá (YAGNI).

**D8. Programado vem da própria API e é versionado por inserção.** O
`timetable` já traz as partidas por tipo de dia, então o scraping do site do
Fênix deixa de ser necessário. Não sobrescrevemos: `service_id` novo = versão
nova, e as antigas ficam. Paradas e trajetos ficam para a fase 2: não vêm da
API e não bloqueiam a coleta.

**D9. GORM para acesso a dados; migrações em SQL.** Os repositórios usam
structs mapeadas e `clause.OnConflict` em vez de strings SQL, por legibilidade.
As migrações continuam em SQL (goose), porque hypertable e compressão do
TimescaleDB não existem em ORM nenhum. Tipos que o GORM não conhece
(`interval`, `boolean[]`, `geography`) ficam em `internal/postgres/models.go`.
Custo aceito: `updated_at` muda a cada recarga do catálogo, não só quando o dado muda.

**D10. Paradas e trajetos vêm do `trip-details` da própria API.** Um GET por
sentido traz o trajeto (encoded polyline, convertido pelo PostGIS com
`ST_LineFromEncodedPolyline`) e as paradas em ordem, com o tempo programado
até cada uma (`int`, em segundos). Os IDs de parada são os oficiais. Plano B
(OpenStreetMap) descartado. Os itinerários são carregados em segundo plano
depois da carga inicial e recarregados junto com o catálogo, dividindo o
limitador: ~11 min por recarga, com a coleta de posições a ~3,2 req/s nesse
período. Sequência de paradas segue a regra de D8 (`last_seen_at`). O trajeto é
sobrescrito: não precisamos de histórico de trajeto por enquanto. Validação
(06/12/2026): mediana de 3,2 m entre o GPS do ônibus e o trajeto do sentido.

## Perguntas em aberto (medir, não chutar)

- Qual tabela vale num dia? Hipótese: a de maior `valid_from` ≤ data, entre as
  que têm aquele dia da semana. Feriados provavelmente usam "Domingos". Conferir.
- Com horas ≥ 24 existindo, por que o sábado ainda tem "00:05"? Provável: partida do próprio sábado de madrugada. Conferir com dados ao vivo.

- Quantos sentidos ficam ativos no pico (seg 7–8 h)? Isso define se 4 req/s chega a ~30 s de resolução.
- De quanto em quanto tempo o GPS do ônibus atualiza `positionTime`? Consultar mais rápido que isso é desperdício.
- O `seq` do veículo é a última parada passada ou a próxima?
- O `vehicleId` muda de sentido ao fim da viagem? (afeta a reconstrução de viagens na fase 3)
