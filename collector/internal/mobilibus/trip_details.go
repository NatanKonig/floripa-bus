package mobilibus

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

// Também traz services e vehicles, ignorados: já vêm do timetable e do
// vehicles. Atenção: aqui o positionTime dos veículos vem com sufixo "Z",
// mas é hora local.
type tripDetailsResponse struct {
	Shape string `json:"shape"`
	Stops []struct {
		StopID    int64   `json:"stopId"`
		Name      string  `json:"name"`
		Latitude  float64 `json:"lat"`
		Longitude float64 `json:"lng"`
		Offset    int     `json:"int"` // segundos desde a partida até a parada
	} `json:"stops"`
}

// TripDetails busca o trajeto e a sequência de paradas de um sentido.
func (client *Client) TripDetails(ctx context.Context, tripID int64) (domain.Itinerary, error) {
	var response tripDetailsResponse
	parameters := url.Values{"trip_id": {strconv.FormatInt(tripID, 10)}}
	if err := client.get(ctx, "trip-details", parameters, &response); err != nil {
		return domain.Itinerary{}, err
	}

	itinerary := domain.Itinerary{TripID: tripID, EncodedShape: response.Shape}
	for index, stop := range response.Stops {
		itinerary.Stops = append(itinerary.Stops, domain.Stop{
			ID:        stop.StopID,
			Name:      stop.Name,
			Latitude:  stop.Latitude,
			Longitude: stop.Longitude,
		})
		itinerary.Sequence = append(itinerary.Sequence, domain.ItineraryStop{
			TripID:          tripID,
			Sequence:        index + 1,
			StopID:          stop.StopID,
			ScheduledOffset: time.Duration(stop.Offset) * time.Second,
		})
	}
	return itinerary, nil
}
