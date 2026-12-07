package postgres

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

type ObservationRepository struct {
	database *gorm.DB
}

func NewObservationRepository(database *gorm.DB) *ObservationRepository {
	return &ObservationRepository{database: database}
}

// Save grava consultas e posições numa transação e devolve quantas posições
// eram novas; posição repetida é descartada pela chave única.
func (repository *ObservationRepository) Save(ctx context.Context, polls []domain.Poll, positions []domain.VehiclePosition) (int64, error) {
	pollRows := make([]poll, 0, len(polls))
	for _, item := range polls {
		pollRows = append(pollRows, poll{
			PolledAt: item.PolledAt, TripID: item.TripID, HTTPStatus: item.HTTPStatus,
			VehicleCount: item.VehicleCount, LatencyMs: item.Latency.Milliseconds(),
		})
	}
	positionRows := make([]vehiclePosition, 0, len(positions))
	for _, item := range positions {
		positionRows = append(positionRows, vehiclePosition{
			PositionAt: item.PositionAt, VehicleID: item.VehicleID, FetchedAt: item.FetchedAt,
			TripID: item.TripID, RouteID: item.RouteID,
			Location: point{Latitude: item.Latitude, Longitude: item.Longitude},
			Heading:  item.Heading, DelaySeconds: item.DelaySeconds, PercentTravelled: item.PercentTravelled,
			ScheduledStart: interval(item.ScheduledStart),
			StopSequence:   item.StopSequence,
		})
	}

	var inserted int64
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if len(pollRows) > 0 {
			if err := transaction.Create(&pollRows).Error; err != nil {
				return fmt.Errorf("salvar consultas: %w", err)
			}
		}
		if len(positionRows) > 0 {
			result := transaction.Clauses(clause.OnConflict{DoNothing: true}).Create(&positionRows)
			if result.Error != nil {
				return fmt.Errorf("salvar posições: %w", result.Error)
			}
			inserted = result.RowsAffected
		}
		return nil
	})
	return inserted, err
}
