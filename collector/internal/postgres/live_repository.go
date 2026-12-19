package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

type LiveRepository struct {
	database *gorm.DB
}

func NewLiveRepository(database *gorm.DB) *LiveRepository {
	return &LiveRepository{database: database}
}

type LiveVehicle struct {
	VehicleID        string       `json:"vehicleId"`
	TripID           int64        `json:"tripId"`
	RouteID          int64        `json:"routeId"`
	Longitude        float64      `json:"lng"`
	Latitude         float64      `json:"lat"`
	Heading          int          `json:"heading"`
	PositionAt       time.Time    `json:"positionAt"`
	PercentTravelled int          `json:"percentTravelled"`
	StopSequence     *int         `json:"stopSequence"`
	ScheduledStart   int          `json:"scheduledStart"` // segundos desde 00:00
	Readings         [][2]float64 `json:"readings"`       // [segundos Unix, fração do trajeto]
}

func (repository *LiveRepository) Live(ctx context.Context, since time.Time) ([]LiveVehicle, error) {
	var rows []struct {
		LiveVehicle
		Fraction *float64
	}
	err := repository.database.WithContext(ctx).Raw(`
		SELECT v.vehicle_id, v.trip_id, v.route_id,
			ST_X(v.location::geometry) AS longitude, ST_Y(v.location::geometry) AS latitude,
			v.heading, v.position_at, v.percent_travelled, v.stop_sequence,
			extract(epoch FROM v.scheduled_start)::int AS scheduled_start,
			round(ST_LineLocatePoint(rd.shape::geometry, v.location::geometry)::numeric, 5) AS fraction
		FROM vehicle_position v
		LEFT JOIN route_direction rd USING (trip_id)
		WHERE v.position_at > ?
		ORDER BY v.vehicle_id, v.position_at`, since).
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ler posições ao vivo: %w", err)
	}

	vehicles := []LiveVehicle{}
	for _, row := range rows {
		last := len(vehicles) - 1
		sameRun := last >= 0 && vehicles[last].VehicleID == row.VehicleID &&
			vehicles[last].TripID == row.TripID && vehicles[last].ScheduledStart == row.ScheduledStart
		var readings [][2]float64
		if sameRun {
			readings = vehicles[last].Readings
		}
		if row.Fraction != nil {
			readings = append(readings, [2]float64{float64(row.PositionAt.Unix()), *row.Fraction})
		}
		vehicle := row.LiveVehicle
		vehicle.Readings = readings
		if vehicle.Readings == nil {
			vehicle.Readings = [][2]float64{}
		}
		if last >= 0 && vehicles[last].VehicleID == row.VehicleID {
			vehicles[last] = vehicle
		} else {
			vehicles = append(vehicles, vehicle)
		}
	}
	return vehicles, nil
}

type NetworkDirection struct {
	RouteID  int64           `json:"routeId"`
	Headsign string          `json:"headsign"`
	Shape    json.RawMessage `json:"shape"` // [[lng, lat], ...]
	Stops    []NetworkStop   `json:"stops"`
}

type NetworkStop struct {
	Sequence  int     `json:"sequence"`
	Name      string  `json:"name"`
	Longitude float64 `json:"lng"`
	Latitude  float64 `json:"lat"`
}

type Network struct {
	Routes     map[string][2]string        `json:"routes"`
	Directions map[string]NetworkDirection `json:"directions"`
}

func (repository *LiveRepository) Network(ctx context.Context) (Network, error) {
	database := repository.database.WithContext(ctx)
	network := Network{Routes: map[string][2]string{}, Directions: map[string]NetworkDirection{}}

	var routes []struct {
		RouteID   int64
		ShortName string
		LongName  string
	}
	if err := database.Raw("SELECT route_id, short_name, long_name FROM route").Scan(&routes).Error; err != nil {
		return Network{}, fmt.Errorf("ler linhas: %w", err)
	}
	for _, route := range routes {
		network.Routes[strconv.FormatInt(route.RouteID, 10)] = [2]string{route.ShortName, route.LongName}
	}

	// Tolerância de ~2 m: com os ~10 m do export do dia, o traçado cortava
	// esquinas e saía da rua em zoom de bairro.
	var directions []struct {
		TripID   int64
		RouteID  int64
		Headsign string
		Shape    string
	}
	err := database.Raw(`
		SELECT trip_id, route_id, headsign,
			(ST_AsGeoJSON(ST_Simplify(shape::geometry, 0.00002), 5)::json -> 'coordinates')::text AS shape
		FROM route_direction
		WHERE shape IS NOT NULL`).Scan(&directions).Error
	if err != nil {
		return Network{}, fmt.Errorf("ler sentidos: %w", err)
	}
	for _, direction := range directions {
		network.Directions[strconv.FormatInt(direction.TripID, 10)] = NetworkDirection{
			RouteID: direction.RouteID, Headsign: direction.Headsign,
			Shape: json.RawMessage(direction.Shape), Stops: []NetworkStop{},
		}
	}

	// A mesma posição na sequência pode ter tido outra parada numa versão
	// antiga do itinerário: vale a vista por último.
	var stops []struct {
		TripID int64
		NetworkStop
	}
	err = database.Raw(`
		SELECT DISTINCT ON (rds.trip_id, rds.stop_sequence)
			rds.trip_id, rds.stop_sequence AS sequence, s.name,
			ST_X(s.location::geometry) AS longitude, ST_Y(s.location::geometry) AS latitude
		FROM route_direction_stop rds
		JOIN stop s USING (stop_id)
		ORDER BY rds.trip_id, rds.stop_sequence, rds.last_seen_at DESC`).Scan(&stops).Error
	if err != nil {
		return Network{}, fmt.Errorf("ler paradas: %w", err)
	}
	for _, item := range stops {
		key := strconv.FormatInt(item.TripID, 10)
		if direction, found := network.Directions[key]; found {
			direction.Stops = append(direction.Stops, item.NetworkStop)
			network.Directions[key] = direction
		}
	}
	return network, nil
}

func (repository *LiveRepository) Timetable(ctx context.Context) (domain.Timetable, error) {
	database := repository.database.WithContext(ctx)
	var services []struct {
		ServiceID   int64
		Description string
		Weekdays    string
		ValidFrom   *time.Time
	}
	err := database.Raw(`
		SELECT service_id, description, valid_from, array_to_string(weekdays, '') AS weekdays
		FROM service`).Scan(&services).Error
	if err != nil {
		return domain.Timetable{}, fmt.Errorf("ler calendários: %w", err)
	}

	var timetable domain.Timetable
	for _, row := range services {
		service := domain.Service{ID: row.ServiceID, Description: row.Description, ValidFrom: row.ValidFrom}
		for index, flag := range row.Weekdays {
			if index < len(service.Weekdays) {
				service.Weekdays[index] = flag == 't'
			}
		}
		timetable.Services = append(timetable.Services, service)
	}

	var departures []struct {
		RouteID          int64
		DirectionID      int16
		ServiceID        int64
		DepartureSeconds int64
		ArrivalSeconds   int64
	}
	err = database.Raw(`
		SELECT route_id, direction_id, service_id,
			extract(epoch FROM departure_time)::bigint AS departure_seconds,
			extract(epoch FROM arrival_time)::bigint AS arrival_seconds
		FROM scheduled_departure`).Scan(&departures).Error
	if err != nil {
		return domain.Timetable{}, fmt.Errorf("ler partidas: %w", err)
	}
	for _, row := range departures {
		timetable.Departures = append(timetable.Departures, domain.ScheduledDeparture{
			RouteID: row.RouteID, DirectionID: row.DirectionID, ServiceID: row.ServiceID,
			Departure: time.Duration(row.DepartureSeconds) * time.Second,
			Arrival:   time.Duration(row.ArrivalSeconds) * time.Second,
		})
	}
	return timetable, nil
}

// CollectedHours conta, por dia local AAAA-MM-DD, as horas com ao menos uma
// consulta bem-sucedida.
func (repository *LiveRepository) CollectedHours(ctx context.Context, from, to time.Time) (map[string]int, error) {
	var rows []struct {
		Day   string
		Hours int
	}
	err := repository.database.WithContext(ctx).Raw(`
		SELECT to_char(polled_at AT TIME ZONE @zone, 'YYYY-MM-DD') AS day,
			count(DISTINCT extract(hour FROM polled_at AT TIME ZONE @zone))::int AS hours
		FROM poll
		WHERE http_status = 200 AND polled_at >= @from AND polled_at < @to
		GROUP BY 1`,
		map[string]any{"from": from, "to": to, "zone": domain.TimeZone}).
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ler cobertura da coleta: %w", err)
	}
	hours := make(map[string]int, len(rows))
	for _, row := range rows {
		hours[row.Day] = row.Hours
	}
	return hours, nil
}

// RouteHistory calcula as métricas da D17 por dia e hora local.
func (repository *LiveRepository) RouteHistory(ctx context.Context, routeID int64, from, to time.Time) ([]domain.HourlyMetric, error) {
	var metrics []domain.HourlyMetric
	// readings materializado: sem ele o Postgres adia o ST_LineLocatePoint para
	// depois da ordenação e arrasta a geometria inteira (ver export-speed.sql).
	err := repository.database.WithContext(ctx).Raw(`
		WITH readings AS MATERIALIZED (
			SELECT v.vehicle_id, v.trip_id, rd.direction_id, v.scheduled_start, v.percent_travelled,
				v.position_at AT TIME ZONE @zone AS local_at,
				(v.position_at AT TIME ZONE @zone - v.scheduled_start + interval '12 hours')::date + v.scheduled_start AS departure_at,
				ST_LineLocatePoint(rd.shape::geometry, v.location::geometry) AS fraction
			FROM vehicle_position v
			JOIN route_direction rd USING (trip_id)
			WHERE v.route_id = @route AND v.position_at >= @from AND v.position_at < @to AND rd.shape IS NOT NULL
		), runs AS (
			SELECT vehicle_id, direction_id, scheduled_start, departure_at,
				min(local_at) FILTER (WHERE percent_travelled >= 50) AS middle_at,
				max(local_at) FILTER (WHERE percent_travelled <= 5) AS left_at,
				min(local_at) FILTER (WHERE percent_travelled >= 95) AS arrived_at,
				least(max(fraction) - min(fraction), (max(percent_travelled) - min(percent_travelled)) / 100.0) AS progress
			FROM readings
			GROUP BY departure_at, vehicle_id, trip_id, direction_id, scheduled_start
		), passages AS (
			SELECT middle_at, middle_at - lag(middle_at) OVER (PARTITION BY direction_id ORDER BY middle_at) AS gap
			FROM runs WHERE middle_at IS NOT NULL
		)
		SELECT to_char(local_at, 'YYYY-MM-DD') AS day, extract(hour FROM local_at)::int AS hour, 'buses' AS metric,
			count(DISTINCT vehicle_id)::float8 AS value
		FROM readings GROUP BY 1, 2
		UNION ALL
		SELECT to_char(departure_at, 'YYYY-MM-DD'), extract(hour FROM departure_at)::int, 'seen',
			count(DISTINCT (direction_id, scheduled_start))
		FROM runs WHERE progress >= 0.3 GROUP BY 1, 2
		UNION ALL
		SELECT to_char(middle_at, 'YYYY-MM-DD'), extract(hour FROM middle_at)::int, 'headway',
			percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM gap) / 60)
		FROM passages WHERE gap > interval '0' AND gap < interval '3 hours' GROUP BY 1, 2
		UNION ALL
		SELECT to_char(left_at, 'YYYY-MM-DD'), extract(hour FROM left_at)::int, 'trip',
			percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM arrived_at - left_at) / 60)
		FROM runs WHERE left_at < middle_at AND middle_at < arrived_at AND arrived_at - left_at < interval '4 hours' GROUP BY 1, 2`,
		map[string]any{"route": routeID, "from": from, "to": to, "zone": domain.TimeZone}).
		Scan(&metrics).Error
	if err != nil {
		return nil, fmt.Errorf("ler histórico da linha: %w", err)
	}
	return metrics, nil
}
