-- +goose Up
CREATE TABLE stop (
    stop_id    bigint PRIMARY KEY,
    name       text NOT NULL,
    location   geography(Point, 4326) NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE route_direction_stop (
    trip_id          bigint NOT NULL REFERENCES route_direction,
    stop_sequence    smallint NOT NULL,
    stop_id          bigint NOT NULL REFERENCES stop,
    scheduled_offset interval NOT NULL,
    first_seen_at    timestamptz NOT NULL DEFAULT now(),
    last_seen_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (trip_id, stop_sequence, stop_id)
);

CREATE INDEX idx_route_direction_stop_stop_id ON route_direction_stop (stop_id);

ALTER TABLE route_direction ADD COLUMN shape geography(LineString, 4326);

ALTER TABLE vehicle_position ADD COLUMN stop_sequence smallint;

-- +goose Down
ALTER TABLE vehicle_position DROP COLUMN stop_sequence;
ALTER TABLE route_direction DROP COLUMN shape;
DROP TABLE route_direction_stop;
DROP TABLE stop;
