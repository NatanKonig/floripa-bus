-- +goose Up
CREATE TABLE alert (
    alert_id      bigint PRIMARY KEY,
    cause         text NOT NULL,
    effect        text NOT NULL,
    title         text NOT NULL,
    description   text NOT NULL,
    route_ids     bigint[] NOT NULL,
    active_from   timestamptz NOT NULL,
    active_to     timestamptz,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE alert;
