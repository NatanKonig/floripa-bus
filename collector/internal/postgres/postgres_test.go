package postgres

import (
	"os"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

// newTestDatabase conecta no banco de teste, aplica as migrações e limpa as
// tabelas. Sem TEST_DATABASE_URL (ex: CI sem banco) os testes são pulados.
func newTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL não definida; rode `make up` e `make test`")
	}

	database, err := Open(databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Migrate(t.Context(), database); err != nil {
		t.Fatal(err)
	}
	if err := database.Exec("TRUNCATE alert, vehicle_position, poll, route_direction_stop, stop, scheduled_departure, service, route_direction, route").Error; err != nil {
		t.Fatal(err)
	}
	return database
}

func queryInt(t *testing.T, database *gorm.DB, sql string) int {
	t.Helper()
	var value int
	if err := database.Raw(sql).Scan(&value).Error; err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return value
}

func TestMigrateIsIdempotent(t *testing.T) {
	database := newTestDatabase(t)

	applied, err := Migrate(t.Context(), database)
	if err != nil || applied != 0 {
		t.Errorf("Migrate() de novo = %d, %v; esperado 0 aplicadas", applied, err)
	}
}

func TestSaveTimetable(t *testing.T) {
	database := newTestDatabase(t)
	repository := NewCatalogRepository(database)
	validFrom := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)

	timetable := domain.Timetable{
		Directions: []domain.Direction{{TripID: 10, RouteID: 1, DirectionID: 0, Headsign: "Centro"}},
		Services: []domain.Service{{
			ID: 100, Description: "Dias Úteis (23-11-2026)", ValidFrom: &validFrom,
			Weekdays: [7]bool{false, true, true, true, true, true, false},
		}},
		Departures: []domain.ScheduledDeparture{{
			RouteID: 1, DirectionID: 0, ServiceID: 100,
			Departure: 25*time.Hour + 10*time.Minute, Arrival: 25*time.Hour + 50*time.Minute,
		}},
	}

	if err := repository.SaveRoutes(t.Context(), []domain.Route{{ID: 1, ShortName: "138"}}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := repository.SaveTimetable(t.Context(), timetable); err != nil {
			t.Fatal(err)
		}
	}

	read, err := NewLiveRepository(database).Timetable(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Services) != 1 || read.Services[0].Weekdays != timetable.Services[0].Weekdays ||
		read.Services[0].ValidFrom == nil || !read.Services[0].ValidFrom.Equal(validFrom) {
		t.Errorf("Timetable().Services = %+v, esperado o calendário gravado", read.Services)
	}
	if len(read.Departures) != 1 || read.Departures[0] != (domain.ScheduledDeparture{
		RouteID: 1, ServiceID: 100, Departure: 25*time.Hour + 10*time.Minute, Arrival: 25*time.Hour + 50*time.Minute,
	}) {
		t.Errorf("Timetable().Departures = %+v, esperado a partida 25:10", read.Departures)
	}
	if got := queryInt(t, database, "SELECT count(*) FROM scheduled_departure"); got != 1 {
		t.Errorf("partidas após salvar 2 vezes = %d, esperado 1", got)
	}
	if got := queryInt(t, database,
		"SELECT count(*) FROM scheduled_departure WHERE departure_time = '25:10:00' AND last_seen_at > first_seen_at"); got != 1 {
		t.Errorf("partidas 25:10 com last_seen_at renovado = %d, esperado 1", got)
	}
	if got := queryInt(t, database,
		"SELECT count(*) FROM service WHERE valid_from = '2026-11-23' AND weekdays[2] AND NOT weekdays[1]"); got != 1 {
		t.Errorf("calendários com valid_from e dias da semana = %d, esperado 1", got)
	}
}

func TestSaveObservations(t *testing.T) {
	database := newTestDatabase(t)
	repository := NewObservationRepository(database)
	now := time.Now().Truncate(time.Second)

	polls := []domain.Poll{
		{PolledAt: now, TripID: 10, HTTPStatus: 200, VehicleCount: 1, Latency: 450 * time.Millisecond},
		{PolledAt: now, TripID: 11, HTTPStatus: 0, VehicleCount: 0},
	}
	position := domain.VehiclePosition{
		VehicleID: "23357", PositionAt: now, FetchedAt: now, TripID: 10, RouteID: 1,
		Latitude: -27.602233, Longitude: -48.547975, Heading: 140, DelaySeconds: -26,
		PercentTravelled: 6, ScheduledStart: 17*time.Hour + 40*time.Minute, StopSequence: 2,
	}

	inserted, err := repository.Save(t.Context(), polls, []domain.VehiclePosition{position, position})
	if err != nil {
		t.Fatal(err)
	}
	if inserted != 1 {
		t.Errorf("Save() inseridas = %d, esperado 1 (a segunda é duplicata)", inserted)
	}

	inserted, err = repository.Save(t.Context(), nil, []domain.VehiclePosition{position})
	if err != nil || inserted != 0 {
		t.Errorf("Save() da mesma posição = %d, %v; esperado 0 inseridas", inserted, err)
	}

	if got := queryInt(t, database, "SELECT count(*) FROM poll"); got != 2 {
		t.Errorf("count(poll) = %d, esperado 2", got)
	}
	if got := queryInt(t, database, `
		SELECT count(*) FROM vehicle_position
		WHERE scheduled_start = '17:40:00' AND stop_sequence = 2
		  AND abs(ST_Y(location::geometry) - -27.602233) < 1e-6
		  AND abs(ST_X(location::geometry) - -48.547975) < 1e-6`); got != 1 {
		t.Errorf("posições com coordenadas e partida corretas = %d, esperado 1", got)
	}
}

func TestSaveItinerary(t *testing.T) {
	database := newTestDatabase(t)
	repository := NewCatalogRepository(database)

	if err := repository.SaveRoutes(t.Context(), []domain.Route{{ID: 1, ShortName: "138"}}); err != nil {
		t.Fatal(err)
	}
	timetable := domain.Timetable{Directions: []domain.Direction{{TripID: 10, RouteID: 1, Headsign: "Centro"}}}
	if err := repository.SaveTimetable(t.Context(), timetable); err != nil {
		t.Fatal(err)
	}

	itinerary := domain.Itinerary{
		TripID:       10,
		EncodedShape: "_p~iF~ps|U_ulLnnqC_mqNvxq`@", // exemplo da documentação do Google: 3 pontos
		Stops: []domain.Stop{
			{ID: 100, Name: "Terminal", Latitude: -27.598, Longitude: -48.553},
			{ID: 200, Name: "Ponto", Latitude: -27.602, Longitude: -48.547},
			{ID: 100, Name: "Terminal", Latitude: -27.598, Longitude: -48.553}, // linha circular: volta ao início
		},
		Sequence: []domain.ItineraryStop{
			{TripID: 10, Sequence: 1, StopID: 100, ScheduledOffset: 0},
			{TripID: 10, Sequence: 2, StopID: 200, ScheduledOffset: 168 * time.Second},
			{TripID: 10, Sequence: 3, StopID: 100, ScheduledOffset: 47 * time.Minute},
		},
	}
	for range 2 {
		if err := repository.SaveItinerary(t.Context(), itinerary); err != nil {
			t.Fatal(err)
		}
	}
	// Recarregar a tabela horária não pode apagar o trajeto.
	if err := repository.SaveTimetable(t.Context(), timetable); err != nil {
		t.Fatal(err)
	}

	if got := queryInt(t, database, "SELECT count(*) FROM stop"); got != 2 {
		t.Errorf("count(stop) = %d, esperado 2", got)
	}
	if got := queryInt(t, database,
		"SELECT count(*) FROM route_direction_stop WHERE last_seen_at > first_seen_at"); got != 3 {
		t.Errorf("sequência com last_seen_at renovado = %d, esperado 3", got)
	}
	if got := queryInt(t, database,
		"SELECT ST_NPoints(shape::geometry) FROM route_direction WHERE trip_id = 10"); got != 3 {
		t.Errorf("pontos do trajeto = %d, esperado 3", got)
	}
	if got := queryInt(t, database,
		"SELECT count(*) FROM route_direction_stop WHERE stop_sequence = 3 AND scheduled_offset = '00:47:00'"); got != 1 {
		t.Errorf("parada 3 com offset de 47 min = %d, esperado 1", got)
	}
}

func TestSaveAlerts(t *testing.T) {
	database := newTestDatabase(t)
	repository := NewCatalogRepository(database)
	activeFrom := time.Date(2026, 12, 6, 7, 29, 1, 0, time.UTC)

	alert := domain.Alert{
		ID: 16630, Cause: "OTHER_CAUSE", Effect: "DETOUR", Title: "Desvio", Description: "Ponto final na entrada da rua",
		RouteIDs: []int64{176151, 38017}, ActiveFrom: activeFrom,
	}
	if err := repository.SaveAlerts(t.Context(), []domain.Alert{alert}); err != nil {
		t.Fatal(err)
	}
	alert.Title = "Desvio prorrogado"
	if err := repository.SaveAlerts(t.Context(), []domain.Alert{alert}); err != nil {
		t.Fatal(err)
	}
	if err := repository.SaveAlerts(t.Context(), nil); err != nil {
		t.Fatalf("SaveAlerts(nil) = %v, esperado sem erro", err)
	}

	if got := queryInt(t, database, "SELECT count(*) FROM alert"); got != 1 {
		t.Errorf("count(alert) = %d, esperado 1", got)
	}
	if got := queryInt(t, database, `
		SELECT count(*) FROM alert
		WHERE title = 'Desvio prorrogado' AND 38017 = ANY(route_ids) AND active_to IS NULL
		  AND active_from = '2026-12-06 07:29:01+00' AND last_seen_at > first_seen_at`); got != 1 {
		t.Errorf("alertas com conteúdo atualizado e last_seen_at renovado = %d, esperado 1", got)
	}
}

func TestLiveRepository(t *testing.T) {
	database := newTestDatabase(t)
	catalog := NewCatalogRepository(database)
	if err := catalog.SaveRoutes(t.Context(), []domain.Route{{ID: 1, ShortName: "138", LongName: "Rio Tavares"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveTimetable(t.Context(), domain.Timetable{Directions: []domain.Direction{{TripID: 10, RouteID: 1, Headsign: "Centro"}}}); err != nil {
		t.Fatal(err)
	}
	itinerary := domain.Itinerary{
		TripID:       10,
		EncodedShape: "_p~iF~ps|U_ulLnnqC_mqNvxq`@", // 3 pontos: (38.5, -120.2), (40.7, -120.95), (43.252, -126.453)
		Stops: []domain.Stop{
			{ID: 100, Name: "Terminal", Latitude: 38.5, Longitude: -120.2},
			{ID: 200, Name: "Ponto", Latitude: 40.7, Longitude: -120.95},
		},
		Sequence: []domain.ItineraryStop{
			{TripID: 10, Sequence: 2, StopID: 200},
			{TripID: 10, Sequence: 1, StopID: 100},
		},
	}
	if err := catalog.SaveItinerary(t.Context(), itinerary); err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Second)
	local := now.Add(-2 * time.Minute).In(mustLocation(t))
	scheduledStart := time.Duration(local.Hour())*time.Hour + time.Duration(local.Minute())*time.Minute
	position := func(at time.Time, latitude, longitude float64, stopSequence int) domain.VehiclePosition {
		return domain.VehiclePosition{
			VehicleID: "23357", PositionAt: at, FetchedAt: at, TripID: 10, RouteID: 1,
			Latitude: latitude, Longitude: longitude, ScheduledStart: scheduledStart, StopSequence: stopSequence,
			PercentTravelled: 100 * (stopSequence - 1),
		}
	}
	positions := []domain.VehiclePosition{
		position(now.Add(-48*time.Hour), 38.5, -120.2, 1), // mesma partida, dois dias antes
		position(now.Add(-48*time.Hour+time.Minute), 43.252, -126.453, 2),
		position(now.Add(-10*time.Minute), 38.5, -120.2, 1),
		position(now.Add(-time.Minute), 38.5, -120.2, 1),
		position(now, 43.252, -126.453, 2),
	}
	if _, err := NewObservationRepository(database).Save(t.Context(), nil, positions); err != nil {
		t.Fatal(err)
	}

	repository := NewLiveRepository(database)
	vehicles, err := repository.Live(t.Context(), now.Add(-5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(vehicles) != 1 {
		t.Fatalf("Live() = %d ônibus, esperado 1", len(vehicles))
	}
	got := vehicles[0]
	if !got.PositionAt.Equal(now) || got.StopSequence == nil || *got.StopSequence != 2 || got.ScheduledStart != int(scheduledStart.Seconds()) {
		t.Errorf("Live()[0] = %+v, esperado a posição de agora, próxima parada 2 e a partida programada", got)
	}
	if len(got.Readings) != 2 || got.Readings[0][1] != 0 || got.Readings[1][1] != 1 ||
		got.Readings[1][0] != float64(now.Unix()) {
		t.Errorf("Live()[0].Readings = %v, esperado [[agora-1min 0] [agora 1]]", got.Readings)
	}

	history, err := repository.RouteHistory(t.Context(), 1, now.Add(-72*time.Hour), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	gotMetrics := map[string]float64{}
	for _, metric := range history {
		gotMetrics[metric.Metric] += metric.Value
	}
	if gotMetrics["seen"] != 2 {
		t.Errorf("RouteHistory() = %v, esperado 2 viagens vistas (uma em cada dia)", history)
	}

	network, err := repository.Network(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := [2]string{"138", "Rio Tavares"}; network.Routes["1"] != want {
		t.Errorf("Network().Routes[1] = %v, esperado %v", network.Routes["1"], want)
	}
	direction := network.Directions["10"]
	var gotNames []string
	for _, stop := range direction.Stops {
		gotNames = append(gotNames, stop.Name)
	}
	if direction.Headsign != "Centro" || len(gotNames) != 2 || gotNames[0] != "Terminal" || gotNames[1] != "Ponto" {
		t.Errorf("Network().Directions[10] = %q com paradas %v, esperado Centro com [Terminal Ponto]", direction.Headsign, gotNames)
	}
	if len(direction.Shape) == 0 || direction.Shape[0] != '[' {
		t.Errorf("Network().Directions[10].Shape = %s, esperado lista de coordenadas", direction.Shape)
	}
}

func TestCollectedHours(t *testing.T) {
	database := newTestDatabase(t)
	location := mustLocation(t)
	poll := func(at time.Time, status int) {
		t.Helper()
		if err := database.Exec("INSERT INTO poll (polled_at, trip_id, http_status, vehicle_count, latency_ms) VALUES (?, 1, ?, 0, 1)", at, status).Error; err != nil {
			t.Fatal(err)
		}
	}
	full := time.Date(2026, 12, 7, 0, 10, 0, 0, location)
	for hour := range 24 {
		poll(full.Add(time.Duration(hour)*time.Hour), 200)
	}
	partial := time.Date(2026, 12, 6, 21, 0, 0, 0, location)
	poll(partial, 200)
	poll(partial.Add(time.Hour), 200)
	poll(partial.Add(2*time.Hour), 500) // 23h só com erro: não conta

	got, err := NewLiveRepository(database).CollectedHours(t.Context(), time.Date(2026, 12, 6, 0, 0, 0, 0, location), time.Date(2026, 12, 8, 0, 0, 0, 0, location))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"2026-12-06": 2, "2026-12-07": 24}
	if len(got) != len(want) || got["2026-12-06"] != want["2026-12-06"] || got["2026-12-07"] != want["2026-12-07"] {
		t.Errorf("CollectedHours() = %v, esperado %v (dia local, só consultas 200)", got, want)
	}
}

func mustLocation(t *testing.T) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(domain.TimeZone)
	if err != nil {
		t.Fatal(err)
	}
	return location
}
