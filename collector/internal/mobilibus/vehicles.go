package mobilibus

import (
	"context"
	"log/slog"
	"net/url"
	"strconv"
	"time"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

type vehicleResponse struct {
	VehicleID        string  `json:"vehicleId"`
	PositionTime     string  `json:"positionTime"`
	Latitude         float64 `json:"lat"`
	Longitude        float64 `json:"lng"`
	PercentTravelled int     `json:"percTravelled"`
	Heading          int     `json:"heading"`
	StartTime        string  `json:"startTime"`
	Delay            int     `json:"delay"`
	StopSequence     int     `json:"seq"`
}

// Vehicles busca os ônibus ao vivo de um sentido. Uma lista vazia é uma
// resposta válida: não há ônibus rodando naquele sentido agora.
func (client *Client) Vehicles(ctx context.Context, direction domain.Direction) ([]domain.VehiclePosition, error) {
	var response []vehicleResponse
	parameters := url.Values{"trip_id": {strconv.FormatInt(direction.TripID, 10)}}
	if err := client.get(ctx, "vehicles", parameters, &response); err != nil {
		return nil, err
	}

	fetchedAt := time.Now()
	positions := make([]domain.VehiclePosition, 0, len(response))
	for _, vehicle := range response {
		positionClock, positionErr := domain.ParseClock(vehicle.PositionTime)
		scheduledStart, startErr := domain.ParseClock(vehicle.StartTime)
		// O banco recusa coordenada fora da faixa, e a recusa travaria o lote
		// inteiro de gravação: por isso ela é descartada aqui.
		validCoordinates := vehicle.Latitude >= -90 && vehicle.Latitude <= 90 &&
			vehicle.Longitude >= -180 && vehicle.Longitude <= 180
		if positionErr != nil || startErr != nil || !validCoordinates {
			slog.Warn("posição ignorada: dado inválido",
				"trip_id", direction.TripID, "vehicle_id", vehicle.VehicleID,
				"position_time", vehicle.PositionTime, "start_time", vehicle.StartTime,
				"latitude", vehicle.Latitude, "longitude", vehicle.Longitude)
			continue
		}
		positions = append(positions, domain.VehiclePosition{
			VehicleID:        vehicle.VehicleID,
			PositionAt:       domain.PositionAt(fetchedAt, positionClock, client.location),
			FetchedAt:        fetchedAt,
			TripID:           direction.TripID,
			RouteID:          direction.RouteID,
			Latitude:         vehicle.Latitude,
			Longitude:        vehicle.Longitude,
			Heading:          vehicle.Heading,
			DelaySeconds:     vehicle.Delay,
			PercentTravelled: vehicle.PercentTravelled,
			ScheduledStart:   scheduledStart,
			StopSequence:     vehicle.StopSequence,
		})
	}
	return positions, nil
}
