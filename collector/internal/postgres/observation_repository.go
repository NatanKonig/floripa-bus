package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

type ObservationRepository struct {
	pool *pgxpool.Pool
}

func NewObservationRepository(pool *pgxpool.Pool) *ObservationRepository {
	return &ObservationRepository{pool: pool}
}

// Um único INSERT para o lote inteiro: cada coluna vai como array e o unnest
// transforma os arrays de volta em linhas. Posição repetida (o GPS não
// atualizou desde a última consulta) é descartada pela chave única.
const insertPositions = `
INSERT INTO vehicle_position (
    position_at, vehicle_id, fetched_at, trip_id, route_id, location,
    heading, delay_seconds, percent_travelled, scheduled_start
)
SELECT position_at, vehicle_id, fetched_at, trip_id, route_id,
       ST_SetSRID(ST_MakePoint(longitude, latitude), 4326)::geography,
       heading, delay_seconds, percent_travelled, scheduled_start
FROM unnest(
    $1::timestamptz[], $2::text[], $3::timestamptz[], $4::bigint[], $5::bigint[],
    $6::float8[], $7::float8[], $8::smallint[], $9::integer[], $10::smallint[], $11::interval[]
) AS input(
    position_at, vehicle_id, fetched_at, trip_id, route_id,
    latitude, longitude, heading, delay_seconds, percent_travelled, scheduled_start
)
ON CONFLICT (vehicle_id, position_at) DO NOTHING`

// Save grava consultas e posições numa transação e devolve quantas posições
// eram novas (as demais eram duplicatas).
func (repository *ObservationRepository) Save(ctx context.Context, polls []domain.Poll, positions []domain.VehiclePosition) (int64, error) {
	transaction, err := repository.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("abrir transação: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	if err := copyPolls(ctx, transaction, polls); err != nil {
		return 0, err
	}
	inserted, err := insertPositionBatch(ctx, transaction, positions)
	if err != nil {
		return 0, err
	}

	if err := transaction.Commit(ctx); err != nil {
		return 0, fmt.Errorf("confirmar observações: %w", err)
	}
	return inserted, nil
}

func copyPolls(ctx context.Context, transaction pgx.Tx, polls []domain.Poll) error {
	columns := []string{"polled_at", "trip_id", "http_status", "vehicle_count", "latency_ms"}
	rows := pgx.CopyFromSlice(len(polls), func(index int) ([]any, error) {
		poll := polls[index]
		return []any{poll.PolledAt, poll.TripID, poll.HTTPStatus, poll.VehicleCount, poll.Latency.Milliseconds()}, nil
	})
	if _, err := transaction.CopyFrom(ctx, pgx.Identifier{"poll"}, columns, rows); err != nil {
		return fmt.Errorf("salvar consultas: %w", err)
	}
	return nil
}

func insertPositionBatch(ctx context.Context, transaction pgx.Tx, positions []domain.VehiclePosition) (int64, error) {
	if len(positions) == 0 {
		return 0, nil
	}

	count := len(positions)
	var (
		positionAt       = make([]time.Time, count)
		vehicleID        = make([]string, count)
		fetchedAt        = make([]time.Time, count)
		tripID           = make([]int64, count)
		routeID          = make([]int64, count)
		latitude         = make([]float64, count)
		longitude        = make([]float64, count)
		heading          = make([]int, count)
		delaySeconds     = make([]int, count)
		percentTravelled = make([]int, count)
		scheduledStart   = make([]pgtype.Interval, count)
	)
	for index, position := range positions {
		positionAt[index] = position.PositionAt
		vehicleID[index] = position.VehicleID
		fetchedAt[index] = position.FetchedAt
		tripID[index] = position.TripID
		routeID[index] = position.RouteID
		latitude[index] = position.Latitude
		longitude[index] = position.Longitude
		heading[index] = position.Heading
		delaySeconds[index] = position.DelaySeconds
		percentTravelled[index] = position.PercentTravelled
		scheduledStart[index] = interval(position.ScheduledStart)
	}

	result, err := transaction.Exec(ctx, insertPositions,
		positionAt, vehicleID, fetchedAt, tripID, routeID,
		latitude, longitude, heading, delaySeconds, percentTravelled, scheduledStart)
	if err != nil {
		return 0, fmt.Errorf("salvar posições: %w", err)
	}
	return result.RowsAffected(), nil
}
