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
| 1    | Deploy Oracle + alerta (D18)                           | Docker             | **em andamento (v1.1)**      |
| 1    | Programado: partidas por sentido (vem no `timetable`) | Go                | **feito (v1, local)**            |
| 2    | Paradas e trajetos (`trip-details` da API)            | Go                 | **feito (local)**  |
| 2    | Alertas do operador (`alerts`, a cada 5 min)          | Go                 | **feito (local)**  |
| 3    | Análises: viagens, fantasmas, pontualidade, bunching  | SQL + Go           | depois             |
| 4    | API pública + front three.js                          | Go (D16)           | depois             |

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
    Cat->>API: em segundo plano: trip-details de cada sentido; alerts a cada 5 min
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
| vazio, fora da janela da tabela horária | início da próxima janela, no máximo 30 min (D12) |
| vazio, passou uma partida programada | 1 min depois da partida; o backoff recomeça (D14) |
| erro HTTP / timeout         | backoff igual ao vazio + log de erro       |

Propriedade importante: se o orçamento não der conta (pico), **ninguém é
abandonado**. A fila só anda mais devagar e todos atrasam por igual. O
intervalo *efetivo* é métrica exportada. Assim sabemos a resolução real de cada hora.

A janela de um sentido vai de 15 min antes de cada partida programada até
30 min depois da chegada, pelo calendário vigente (§5.1). Fora dela, o sentido
vazio dorme até a próxima janela (D12).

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
    route }o--o{ alert : "route_ids"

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
    alert {
        bigint alert_id PK "id Mobilibus"
        text cause "padrão GTFS, ex: OTHER_CAUSE"
        text effect "ex: DETOUR, MODIFIED_SERVICE"
        text title
        text description
        bigint[] route_ids "linhas afetadas"
        timestamptz active_from
        timestamptz active_to "null = sem fim"
        timestamptz first_seen_at
        timestamptz last_seen_at "até quando esteve publicado"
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
        smallint stop_sequence "seq: próxima parada"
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
- Horários programados são `interval`, não `time`: as partidas vão até 23:59,
  mas as chegadas passam de 24 h (até "25:00") na madrugada do mesmo dia de operação.
- **Ligação realizado ↔ programado:** `vehicle_position.scheduled_start` (o
  `startTime` da API) = `scheduled_departure.departure_time` do mesmo sentido
  (via `route_direction`) no calendário vigente naquele dia. Partida programada sem nenhuma posição correspondente, num
  período em que o `poll` prova que estávamos consultando, é candidata a viagem fantasma.
- `stop_sequence` da posição é a **próxima parada**, na mesma numeração de
  `route_direction_stop` (em 188 de 192 posições o ônibus está entre a parada
  `seq − 1` e a `seq`).
- `alert`: o conteúdo é atualizado a cada consulta; `last_seen_at` parado
  indica que o alerta saiu do ar. Explica viagens que não rodaram ou rodaram desviadas.
- Fase 3 acrescenta agregados contínuos (pontualidade por linha/hora).

### 5.1 Qualidade dos dados (auditoria de 06/12/2026)

Conferido e correto: 100% das consultas com status 200 (latência média 179 ms);
nenhuma posição fora da Grande Florianópolis ou no futuro; atraso do feed
(`fetched_at − position_at`) com mediana de 26 s e p99 de 61 s; `scheduled_start`
casa com uma partida programada em 160 de 160 viagens; paradas sem duplicatas,
todas a menos de 100 m do trajeto; offsets por parada sempre crescentes, e a
duração do itinerário bate com partida → chegada em 289 de 294 sentidos
(diferença mediana de 32 s); `route_ids` dos alertas existem em `route`.

Regras para as análises (fase 3):

- **Calendário vigente.** A API devolve todas as versões de tabela horária:
  163 linhas têm mais de um "Dias Úteis - Convencional", e 14 ainda usam a de
  18/08/2026. Vale, por linha e por família (descrição sem a data), o maior
  `valid_from` ≤ data. Validado num domingo: as 160 viagens observadas casam com
  "Domingos - Convencional (29-11-2026)". Somar todas as versões multiplica o
  programado por ~5.
- **Feriados não vêm na API.** A fase 3 precisa de uma tabela de feriados.
- **O `delay` da API não é confiável:** −4.192 s (70 min adiantado) com 99% do
  trajeto feito. A pontualidade é calculada por nós, com o offset programado de
  cada parada e o GPS. O `delay` fica gravado só para comparação.
- **Troca de viagem.** Ao terminar uma viagem, o mesmo `vehicle_id` aparece no
  sentido seguinte, às vezes no mesmo minuto. A chave única guarda o primeiro
  registro do ponto.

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
| classe de serviço com `run()` e passos `_privados()` | `type Collector struct` com `Run(ctx)` e métodos minúsculos (minúsculo = privado)    |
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
func (collector *Collector) Run(ctx context.Context) error {
    directions, err := collector.loadCatalog(ctx)
    if err != nil {
        return fmt.Errorf("carregar catálogo: %w", err)
    }
    collector.schedule(directions)
    // ... sobe o writer, os workers e as tarefas de segundo plano
    collector.dispatchUntilDone(ctx)
    // ... espera tudo terminar e grava o pendente
    return nil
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

**D11. Alertas do operador são gravados.** `GET /alerts` a cada 5 min (288
requisições/dia, pelo mesmo limitador). Alertas são efêmeros: o que não for
gravado na hora se perde, e eles separam "a viagem não rodou" de "rodou
desviada" ou "o serviço mudou". Conteúdo atualizado por upsert; `last_seen_at`
mostra até quando o alerta ficou publicado. `affectedEntities.stops` sempre veio
vazio e não é gravado até aparecer.

**D12. Sentido vazio só é vigiado de perto dentro da janela da tabela horária.**
Medido em 07/12/2026 (6h–19h): 25,5% das consultas voltavam vazias, e no pico
(~180–195 sentidos ativos) o teto de 4 req/s deixava cada ônibus a ~60 s. A
janela (partida −15 min até chegada +30 min, calendário vigente) é calculada
no domínio (`domain.Schedule`) a partir das tabelas que o catálogo já carrega,
sem consulta ao banco. Simulada nos dados do dia: corta ~40% das consultas
vazias, e só 91 de 139 mil leituras com ônibus caíram fora da janela (0,07%).
Fora da janela fica uma consulta de segurança a cada 30 min, para viagem
extra, feriado ou tabela errada. Dentro da janela o sentido vazio segue no
backoff normal: essas consultas são a evidência de viagem que não rodou (D5).
Sentido com ônibus não muda: `ACTIVE_INTERVAL` até a viagem acabar.

**D13. Front em `web/`: TypeScript + Vite, sem framework de UI; MapLibre + deck.gl.**
Tela cheia com poucos controles não precisa de React; o deck.gl tem API própria
sem React e desenha na GPU (`TripsLayer` para rastros no tempo), intercalado
no MapLibre (mapa vetorial sem chave, estilo escuro do OpenFreeMap, relevo por
hillshade). O navegador nunca recebe dado bruto: cada leitura vira (segundos
desde 00:00, fração percorrida do trajeto), e o cliente reconstrói o caminho
cortando o desenho do sentido entre leituras, com o horário interpolado pela
distância, então o ônibus anda pela rua. Leituras acima de 90 km/h (projeção
errada em trajeto que passa duas vezes no mesmo lugar) são descartadas e
buracos de mais de 5 min quebram a viagem. Um dia: 5,8 MB de JSON (1,8 MB com
gzip), 8 mil viagens, 660 mil vértices, montados em ~0,1 s. Medido: 60 fps no
pico (320 ônibus) em 1080p e em viewport de celular com CPU 4× mais lenta.
MapLibre fica na 5.x: a 6.x não carrega o worker com o Vite.

**D14. Sentido vazio é consultado logo depois de cada partida programada.**
Medido de 08 a 10/12/2026: dentro da janela (D12), o sentido vazio ficava no
backoff de até 300 s e, no pico, a fila somava mais. 36% das viagens (9,9 mil)
só eram vistas 4 a 10 min depois da partida, com ~17% do trajeto já feito,
contra ~7% nas consultadas em dia. Nessas últimas, o ônibus aparece no feed
43 s depois da partida (p25) e 97 s (mediana). Por isso o sentido vazio é
consultado 1 min depois de cada partida programada e o backoff recomeça do
`IDLE_MIN`: partida +1, +2, +4, +8 min. Custo estimado: ~200 partidas por hora
em sentidos vazios no pico, +2 consultas cada, ~0,1 req/s (3% do teto).

**D15. O site vira Astro (revê a D13): mapa ao vivo na home + páginas estáticas.**
A D13 servia para uma tela só; o site vai ter também uma página por linha e
por ponto, que precisam ser HTML pronto (rápido, achado por busca, com imagem
de compartilhamento). Astro gera o site; mapa e gráficos continuam em
TypeScript puro, como scripts da página, reaproveitando `trips.ts`. A home é o
mapa ao vivo (D16); o acervo fica em `/explorar`, que reproduz qualquer dia
gravado, com dia, hora e linha no endereço (`/explorar?dia=…&hora=…`).
`make web-data` exporta agregados, nunca o dado bruto: um arquivo por dia
completo (`days/AAAA-MM-DD.json`, ~7 MB, só os que faltam), um índice com o
tamanho do acervo (`manifest.json`). O acervo começa no primeiro dia
completo, 07/12/2026: o coletor entrou no ar em 06/12 às 21h, e esse dia
parcial fica fora dos dias e dos totais. Astro 7 exige Node 22 (fixado em `web/.nvmrc`).
Identidade visual: a dos ônibus do sistema, azul e branco. Mapa claro
(OpenFreeMap positron), ônibus em azul forte (`#1446a0`) com borda branca e a
faixa azul-clara (`#38a8e0`) como destaque; não usamos as cores por grupo de
linha da API. O texto descreve os dados, sem julgamento.

**D16. API ao vivo em Go, `net/http` da stdlib (resolve a D7).** O mapa ao
vivo precisa da última posição de cada ônibus, e só o nosso banco tem isso de
forma derivada (o navegador nunca chama a Mobilibus). Fica em
`collector/cmd/api`, no mesmo módulo, para reusar `internal/postgres` e
`internal/config` (pacote `internal` não é importável de outro módulo); a
pasta `api/` da D6 só se ela crescer. Só leitura, sem chave, local até o
deploy. `GET /api/live`: última posição de cada veículo visto nos últimos
3 min, com a fração do trajeto (mesma conta do export) e a próxima parada.
`GET /api/network`: linhas, sentidos (trajeto simplificado) e paradas em
ordem. O catálogo e a tabela horária são lidos uma vez no boot: depois que o
coletor recarrega o catálogo, a API precisa ser reiniciada. O cliente consulta a cada 10 s e anima o ônibus
pelo trajeto entre a fração mostrada e a nova; o custo é até 10 s de atraso
visual. Não consulta a Mobilibus, então roda ao lado do coletor.

**D17. Mapa ao vivo reproduz com ~1,5 min de atraso; linha tem histórico.**
O GPS chega a cada 20 a 60 s; animar só até a última leitura deixava o
ônibus parado a maior parte do tempo. `/api/live` passa a mandar as leituras
dos últimos 5 min de cada ônibus (segundos, fração do trajeto), e o mapa
mostra o instante de 90 s atrás, interpolando entre duas leituras reais: todo
ônibus anda sem parar e nunca recua (as mesmas regras de limpeza do
explorador). O atraso fica escrito na tela. `GET /api/routes/{id}/history`
resume as últimas 3 semanas da linha por hora, sem dado bruto, e o site
compara hoje só com dias do mesmo tipo (útil, sábado ou domingo), que têm a
mesma tabela, e com coleta completa: cada dia vem com `complete`, verdadeiro
se houve consulta bem-sucedida em todas as 24 horas. Dia de coleta parcial
(06/12/2026 começou às 21h) puxava a mediana para zero; dia com o serviço
parado (greve de 15 e 16/12/2026) entra, porque é dado real e a mediana de ~10
dias quase não se move. A cobertura lê a tabela `poll` (~2 s para 3 semanas) e
a API a guarda por dia local. Métricas: ônibus diferentes; viagens vistas (sentido × partida, datadas
pelo instante da partida, para a viagem que cruza a meia-noite não virar
duas) contra as
programadas pelo calendário vigente (a mesma regra do coletor, §5.1;
partidas depois de 24h contam no dia seguinte). Uma viagem só conta como
vista se o ônibus percorreu ao menos 30% do trajeto, pela fração e pelo
`percTravelled`: ônibus parado no terminal às vezes aparece ligado por
instantes a outra partida, e em linha circular a fração pula de 0 a 1 no
terminal. Intervalo entre ônibus
(mediana do tempo entre passagens consecutivas pelo meio do trajeto, no mesmo
sentido); e tempo de viagem (da última leitura até 5% do trajeto à primeira
depois de 95%, passando pelo meio, pela hora de saída). Meio, saída e chegada
usam o `percTravelled` da API, não a fração no desenho: onde o trajeto passa
perto do próprio fim, a fração salta (0,95 com 7% feitos) e a viagem medida
virava 3 min. A tabela usada nas programadas vem com a data de início; se a
linha não teve nenhuma viagem com GPS no dia, o site avisa que a tabela pode
ter sido substituída por outra linha (caso da 468, cujo sábado de jan/2026
passou à V-468 em 28/11/2026 sem sair da API). Mapa: prédios 3D desde o zoom de bairro,
relevo da ilha e céu e luz que acompanham a hora do dia. Ícone do ônibus: um
selo com a silhueta na pintura do sistema (padrão) ou com o número da linha,
à escolha de quem vê.

**D18. Produção: imagens arm64 no GHCR e Docker Compose na VPS.** Mesmo
padrão dos outros projetos na VPS ARM (Oracle), atrás do Traefik que já roda
nela. Mudar a versão de um serviço em `versions.json` na `main` dispara o
GitHub Actions, que cria a tag `<serviço>-v<versão>` e publica
`ghcr.io/natankonig/floripabus-{collector,api,web}` para `linux/arm64`. Os
Dockerfiles compilam no processador do runner (`--platform=$BUILDPLATFORM`:
Go com `GOARCH`, site estático) e a imagem final só copia arquivos, sem
emulação. `docker-compose.prod.yml`: Postgres com a imagem fixada na mesma
versão do desenvolvimento (`pg17.12-ts2.32.2`, para o histórico ser
restaurado sem conversão), sem porta pública e com credenciais obrigatórias no
`.env`; coletor; API; e site (nginx). O Traefik roteia `floripabus.natan.cc`
para o site e `floripabus.natan.cc/api` para a API, então o site fala com a API
no mesmo endereço, sem CORS. As migrações rodam só no coletor; a API depende
dele e, se subir antes das tabelas, o `restart` a traz de volta. `make deploy`
copia o compose para a VPS e faz `pull` + `up -d`. Sem backup externo por ora.
O acervo (`/data`, de `make web-data`) não entra na imagem: o build no Actions
não tem banco. O site lê `manifest.json` no navegador e a pasta `data/` da VPS
é montada no nginx; sem ela, a home mostra só o mapa ao vivo e `/explorar`
avisa que o acervo ainda não foi publicado. A atualização automática do
acervo fica para quando os dados retroativos estiverem definidos.

## Perguntas em aberto (medir, não chutar)

- Feriado usa qual calendário? A API não informa; conferir com dados de um feriado.
- A página web pública de horários do operador consulta posições **por linha**
  (todos os sentidos numa requisição, ~123 linhas ativas no pico contra ~181
  sentidos), mas sem `startTime`, `seq`, `percTravelled` nem `delay`. Vale um
  híbrido (posição pela linha, viagem pelo `vehicles`)? Medir antes.
- De quanto em quanto tempo o GPS do ônibus atualiza `positionTime`? Consultar mais rápido que isso é desperdício.
- O GPS de quem não aparece no feed está desligado ou o ônibus não saiu? Sem
  isso, "não rodou" ≠ "rodou com GPS desligado" (ver CLAUDE.md, cuidados).
