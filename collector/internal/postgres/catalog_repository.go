package postgres

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

type CatalogRepository struct {
	database *gorm.DB
}

func NewCatalogRepository(database *gorm.DB) *CatalogRepository {
	return &CatalogRepository{database: database}
}

func (repository *CatalogRepository) SaveRoutes(ctx context.Context, routes []domain.Route) error {
	rows := make([]route, 0, len(routes))
	for _, item := range routes {
		rows = append(rows, route{RouteID: item.ID, ShortName: item.ShortName, LongName: item.LongName, Color: item.Color})
	}
	err := repository.database.WithContext(ctx).
		Clauses(clause.OnConflict{UpdateAll: true}).
		Create(&rows).Error
	if err != nil {
		return fmt.Errorf("salvar linhas: %w", err)
	}
	return nil
}

func (repository *CatalogRepository) SaveTimetable(ctx context.Context, timetable domain.Timetable) error {
	directions := make([]routeDirection, 0, len(timetable.Directions))
	for _, item := range timetable.Directions {
		directions = append(directions, routeDirection{
			TripID: item.TripID, RouteID: item.RouteID, DirectionID: item.DirectionID, Headsign: item.Headsign,
		})
	}
	services := make([]service, 0, len(timetable.Services))
	for _, item := range timetable.Services {
		services = append(services, service{
			ServiceID: item.ID, Description: item.Description, Weekdays: item.Weekdays[:], ValidFrom: item.ValidFrom,
		})
	}
	departures := make([]scheduledDeparture, 0, len(timetable.Departures))
	for _, item := range timetable.Departures {
		departures = append(departures, scheduledDeparture{
			RouteID: item.RouteID, DirectionID: item.DirectionID, ServiceID: item.ServiceID,
			DepartureTime: interval(item.Departure), ArrivalTime: interval(item.Arrival),
			WheelchairAccessible: item.WheelchairAccessible,
		})
	}

	return repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if len(directions) > 0 {
			if err := transaction.Clauses(clause.OnConflict{UpdateAll: true}).Create(&directions).Error; err != nil {
				return fmt.Errorf("salvar sentidos: %w", err)
			}
		}
		if len(services) > 0 {
			if err := transaction.Clauses(clause.OnConflict{DoNothing: true}).Create(&services).Error; err != nil {
				return fmt.Errorf("salvar calendários: %w", err)
			}
		}
		if len(departures) > 0 {
			renewLastSeen := clause.OnConflict{
				Columns:   []clause.Column{{Name: "route_id"}, {Name: "direction_id"}, {Name: "service_id"}, {Name: "departure_time"}},
				DoUpdates: clause.Assignments(map[string]any{"last_seen_at": gorm.Expr("now()")}),
			}
			if err := transaction.Clauses(renewLastSeen).CreateInBatches(&departures, 500).Error; err != nil {
				return fmt.Errorf("salvar partidas: %w", err)
			}
		}
		return nil
	})
}

// SaveItinerary grava as paradas, a sequência delas no sentido e o trajeto,
// numa transação. O trajeto vai direto na coluna para o upsert do
// SaveTimetable não apagá-lo.
func (repository *CatalogRepository) SaveItinerary(ctx context.Context, itinerary domain.Itinerary) error {
	stops := make([]stop, 0, len(itinerary.Stops))
	seen := map[int64]bool{}
	for _, item := range itinerary.Stops {
		if seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		stops = append(stops, stop{
			StopID: item.ID, Name: item.Name, Location: point{Latitude: item.Latitude, Longitude: item.Longitude},
		})
	}
	sequence := make([]routeDirectionStop, 0, len(itinerary.Sequence))
	for _, item := range itinerary.Sequence {
		sequence = append(sequence, routeDirectionStop{
			TripID: item.TripID, StopSequence: item.Sequence, StopID: item.StopID,
			ScheduledOffset: interval(item.ScheduledOffset),
		})
	}

	return repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if len(stops) > 0 {
			if err := transaction.Clauses(clause.OnConflict{UpdateAll: true}).Create(&stops).Error; err != nil {
				return fmt.Errorf("salvar paradas: %w", err)
			}
		}
		if len(sequence) > 0 {
			renewLastSeen := clause.OnConflict{
				Columns:   []clause.Column{{Name: "trip_id"}, {Name: "stop_sequence"}, {Name: "stop_id"}},
				DoUpdates: clause.Assignments(map[string]any{"last_seen_at": gorm.Expr("now()")}),
			}
			if err := transaction.Clauses(renewLastSeen).Create(&sequence).Error; err != nil {
				return fmt.Errorf("salvar sequência de paradas: %w", err)
			}
		}
		if itinerary.EncodedShape != "" {
			err := transaction.Model(&routeDirection{}).
				Where("trip_id = ?", itinerary.TripID).
				Update("shape", encodedLineString(itinerary.EncodedShape)).
				Error
			if err != nil {
				return fmt.Errorf("salvar trajeto: %w", err)
			}
		}
		return nil
	})
}

func (repository *CatalogRepository) SaveAlerts(ctx context.Context, alerts []domain.Alert) error {
	if len(alerts) == 0 {
		return nil
	}
	rows := make([]alert, 0, len(alerts))
	for _, item := range alerts {
		rows = append(rows, alert{
			AlertID: item.ID, Cause: item.Cause, Effect: item.Effect, Title: item.Title, Description: item.Description,
			RouteIDs: item.RouteIDs, ActiveFrom: item.ActiveFrom, ActiveTo: item.ActiveTo,
		})
	}
	updateContent := clause.OnConflict{
		Columns: []clause.Column{{Name: "alert_id"}},
		DoUpdates: append(
			clause.AssignmentColumns([]string{"cause", "effect", "title", "description", "route_ids", "active_from", "active_to"}),
			clause.Assignment{Column: clause.Column{Name: "last_seen_at"}, Value: gorm.Expr("now()")},
		),
	}
	if err := repository.database.WithContext(ctx).Clauses(updateContent).Create(&rows).Error; err != nil {
		return fmt.Errorf("salvar alertas: %w", err)
	}
	return nil
}
