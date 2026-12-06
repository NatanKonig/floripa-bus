-- +goose Up
CREATE EXTENSION IF NOT EXISTS timescaledb;
CREATE EXTENSION IF NOT EXISTS postgis;

CREATE TABLE route (
    route_id   bigint PRIMARY KEY,
    short_name text NOT NULL,
    long_name  text NOT NULL,
    color      text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE route_direction (
    trip_id      bigint PRIMARY KEY,
    route_id     bigint NOT NULL REFERENCES route,
    direction_id smallint NOT NULL,
    headsign     text NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_route_direction_route_id_direction_id ON route_direction (route_id, direction_id);

CREATE TABLE service (
    service_id    bigint PRIMARY KEY,
    description   text NOT NULL,
    weekdays      boolean[] NOT NULL CHECK (cardinality(weekdays) = 7),
    valid_from    date,
    first_seen_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE scheduled_departure (
    route_id              bigint NOT NULL REFERENCES route,
    direction_id          smallint NOT NULL,
    service_id            bigint NOT NULL REFERENCES service,
    departure_time        interval NOT NULL,
    arrival_time          interval NOT NULL,
    wheelchair_accessible boolean NOT NULL,
    first_seen_at         timestamptz NOT NULL DEFAULT now(),
    last_seen_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (route_id, direction_id, service_id, departure_time)
);

-- Tabelas de alto volume, só com inserção: sem foreign key para não pagar a
-- checagem a cada linha. O trip_id sempre vem de um sentido já salvo no catálogo.
CREATE TABLE poll (
    polled_at     timestamptz NOT NULL,
    trip_id       bigint NOT NULL,
    http_status   smallint NOT NULL,
    vehicle_count smallint NOT NULL,
    latency_ms    integer NOT NULL
);

SELECT create_hypertable('poll', by_range('polled_at', INTERVAL '1 day'));
CREATE INDEX idx_poll_trip_id_polled_at ON poll (trip_id, polled_at DESC);
ALTER TABLE poll SET (timescaledb.compress, timescaledb.compress_segmentby = 'trip_id');
SELECT add_compression_policy('poll', INTERVAL '7 days');

CREATE TABLE vehicle_position (
    position_at       timestamptz NOT NULL,
    vehicle_id        text NOT NULL,
    fetched_at        timestamptz NOT NULL,
    trip_id           bigint NOT NULL,
    route_id          bigint NOT NULL,
    location          geography(Point, 4326) NOT NULL,
    heading           smallint NOT NULL,
    delay_seconds     integer NOT NULL,
    percent_travelled smallint NOT NULL,
    scheduled_start   interval NOT NULL,
    UNIQUE (vehicle_id, position_at)
);

SELECT create_hypertable('vehicle_position', by_range('position_at', INTERVAL '1 day'));
CREATE INDEX idx_vehicle_position_trip_id_position_at ON vehicle_position (trip_id, position_at DESC);
ALTER TABLE vehicle_position SET (
    timescaledb.compress,
    timescaledb.compress_segmentby = 'route_id',
    timescaledb.compress_orderby = 'position_at DESC'
);
SELECT add_compression_policy('vehicle_position', INTERVAL '7 days');

-- +goose Down
DROP TABLE vehicle_position;
DROP TABLE poll;
DROP TABLE scheduled_departure;
DROP TABLE service;
DROP TABLE route_direction;
DROP TABLE route;
DROP EXTENSION IF EXISTS postgis;
DROP EXTENSION IF EXISTS timescaledb;
