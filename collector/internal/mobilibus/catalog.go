package mobilibus

import (
	"context"
	"log/slog"
	"net/url"
	"strconv"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

type routeResponse struct {
	RouteID   int64  `json:"routeId"`
	ShortName string `json:"shortName"`
	LongName  string `json:"longName"`
	Color     string `json:"color"`
}

type timetableResponse struct {
	RouteID   int64 `json:"routeId"`
	Timetable struct {
		Trips []struct {
			TripID          int64  `json:"tripId"`
			TripDescription string `json:"tripDesc"`
			DirectionID     int16  `json:"directionId"`
		} `json:"trips"`
		Directions []struct {
			DirectionID int16 `json:"directionId"`
			Services    []struct {
				ServiceID   int64  `json:"serviceId"`
				Description string `json:"desc"`
				Days        []bool `json:"days"`
				Departures  []struct {
					Departure  string `json:"dep"`
					Arrival    string `json:"arr"`
					Wheelchair int    `json:"wa"`
				} `json:"departures"`
			} `json:"services"`
		} `json:"directions"`
	} `json:"timetable"`
}

func (client *Client) Routes(ctx context.Context) ([]domain.Route, error) {
	var response []routeResponse
	if err := client.get(ctx, "routes", url.Values{}, &response); err != nil {
		return nil, err
	}

	routes := make([]domain.Route, 0, len(response))
	for _, route := range response {
		routes = append(routes, domain.Route{
			ID:        route.RouteID,
			ShortName: route.ShortName,
			LongName:  route.LongName,
			Color:     route.Color,
		})
	}
	return routes, nil
}

// Timetable busca os sentidos e as partidas programadas de uma linha.
// Itens malformados são descartados com aviso no log, para que um horário
// inválido não impeça a coleta da linha inteira.
func (client *Client) Timetable(ctx context.Context, routeID int64) (domain.Timetable, error) {
	var response []timetableResponse
	parameters := url.Values{"route_id": {strconv.FormatInt(routeID, 10)}}
	if err := client.get(ctx, "timetable", parameters, &response); err != nil {
		return domain.Timetable{}, err
	}

	var timetable domain.Timetable
	seenServices := map[int64]bool{}
	for _, item := range response {
		for _, trip := range item.Timetable.Trips {
			timetable.Directions = append(timetable.Directions, domain.Direction{
				TripID:      trip.TripID,
				RouteID:     item.RouteID,
				DirectionID: trip.DirectionID,
				Headsign:    trip.TripDescription,
			})
		}

		for _, direction := range item.Timetable.Directions {
			for _, service := range direction.Services {
				if len(service.Days) != 7 {
					slog.Warn("calendário ignorado: dias da semana malformados",
						"route_id", item.RouteID, "service_id", service.ServiceID, "days", service.Days)
					continue
				}
				if !seenServices[service.ServiceID] {
					seenServices[service.ServiceID] = true
					timetable.Services = append(timetable.Services, domain.Service{
						ID:          service.ServiceID,
						Description: service.Description,
						Weekdays:    [7]bool(service.Days),
						ValidFrom:   domain.ParseValidFrom(service.Description),
					})
				}

				for _, departure := range service.Departures {
					departureTime, departureErr := domain.ParseClock(departure.Departure)
					arrivalTime, arrivalErr := domain.ParseClock(departure.Arrival)
					if departureErr != nil || arrivalErr != nil {
						slog.Warn("partida ignorada: horário inválido",
							"route_id", item.RouteID, "service_id", service.ServiceID,
							"departure", departure.Departure, "arrival", departure.Arrival)
						continue
					}
					timetable.Departures = append(timetable.Departures, domain.ScheduledDeparture{
						RouteID:              item.RouteID,
						DirectionID:          direction.DirectionID,
						ServiceID:            service.ServiceID,
						Departure:            departureTime,
						Arrival:              arrivalTime,
						WheelchairAccessible: departure.Wheelchair == 1,
					})
				}
			}
		}
	}
	return timetable, nil
}
