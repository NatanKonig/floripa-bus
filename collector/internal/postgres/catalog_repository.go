package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

type CatalogRepository struct {
	pool *pgxpool.Pool
}

func NewCatalogRepository(pool *pgxpool.Pool) *CatalogRepository {
	return &CatalogRepository{pool: pool}
}

// updated_at só muda quando algum dado muda de fato.
const upsertRoute = `
INSERT INTO route (route_id, short_name, long_name, color)
VALUES ($1, $2, $3, $4)
ON CONFLICT (route_id) DO UPDATE
SET short_name = excluded.short_name,
    long_name = excluded.long_name,
    color = excluded.color,
    updated_at = now()
WHERE (route.short_name, route.long_name, route.color)
    IS DISTINCT FROM (excluded.short_name, excluded.long_name, excluded.color)`

const upsertDirection = `
INSERT INTO route_direction (trip_id, route_id, direction_id, headsign)
VALUES ($1, $2, $3, $4)
ON CONFLICT (trip_id) DO UPDATE
SET route_id = excluded.route_id,
    direction_id = excluded.direction_id,
    headsign = excluded.headsign,
    updated_at = now()
WHERE (route_direction.route_id, route_direction.direction_id, route_direction.headsign)
    IS DISTINCT FROM (excluded.route_id, excluded.direction_id, excluded.headsign)`

const insertService = `
INSERT INTO service (service_id, description, weekdays, valid_from)
VALUES ($1, $2, $3, $4)
ON CONFLICT (service_id) DO NOTHING`

// last_seen_at é renovado a cada recarga: partida que some da API sem troca
// de calendário fica com last_seen_at parado no passado.
const upsertDeparture = `
INSERT INTO scheduled_departure
    (route_id, direction_id, service_id, departure_time, arrival_time, wheelchair_accessible)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (route_id, direction_id, service_id, departure_time) DO UPDATE
SET last_seen_at = now()`

func (repository *CatalogRepository) SaveRoutes(ctx context.Context, routes []domain.Route) error {
	batch := &pgx.Batch{}
	for _, route := range routes {
		batch.Queue(upsertRoute, route.ID, route.ShortName, route.LongName, route.Color)
	}
	if err := repository.pool.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("salvar linhas: %w", err)
	}
	return nil
}

// SaveTimetable grava sentidos, calendários e partidas de uma linha numa
// única transação.
func (repository *CatalogRepository) SaveTimetable(ctx context.Context, timetable domain.Timetable) error {
	batch := &pgx.Batch{}
	for _, direction := range timetable.Directions {
		batch.Queue(upsertDirection, direction.TripID, direction.RouteID, direction.DirectionID, direction.Headsign)
	}
	for _, service := range timetable.Services {
		batch.Queue(insertService, service.ID, service.Description, service.Weekdays[:], service.ValidFrom)
	}
	for _, departure := range timetable.Departures {
		batch.Queue(upsertDeparture,
			departure.RouteID, departure.DirectionID, departure.ServiceID,
			interval(departure.Departure), interval(departure.Arrival), departure.WheelchairAccessible)
	}

	transaction, err := repository.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("abrir transação: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	if err := transaction.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("salvar tabela horária: %w", err)
	}
	if err := transaction.Commit(ctx); err != nil {
		return fmt.Errorf("confirmar tabela horária: %w", err)
	}
	return nil
}
