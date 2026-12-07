package mobilibus

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

const testProjectID = 332

func newTestClient(t *testing.T, wantPath string, wantQuery map[string]string, status int, body []byte) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != wantPath {
			t.Errorf("path = %s, esperado %s", request.URL.Path, wantPath)
		}
		if got := request.URL.Query().Get("project_id"); got != "332" {
			t.Errorf("project_id = %q, esperado 332", got)
		}
		for key, want := range wantQuery {
			if got := request.URL.Query().Get(key); got != want {
				t.Errorf("%s = %q, esperado %q", key, got, want)
			}
		}
		writer.WriteHeader(status)
		_, _ = writer.Write(body)
	}))
	t.Cleanup(server.Close)

	client, err := NewClient(server.URL, testProjectID)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func TestRoutes(t *testing.T) {
	client := newTestClient(t, "/routes", nil, http.StatusOK, readTestdata(t, "routes.json"))

	got, err := client.Routes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Route{ID: 38007, ShortName: "138", LongName: "Volta ao Morro Sul via Lauro Linhares", Color: "#ffc100"}
	if len(got) != 2 || got[0] != want {
		t.Errorf("Routes() = %+v, esperado 2 linhas começando por %+v", got, want)
	}
}

func TestTimetable(t *testing.T) {
	client := newTestClient(t, "/timetable", map[string]string{"route_id": "517296"}, http.StatusOK, readTestdata(t, "timetable.json"))

	got, err := client.Timetable(t.Context(), 517296)
	if err != nil {
		t.Fatal(err)
	}

	wantDirection := domain.Direction{TripID: 2378204, RouteID: 517296, DirectionID: 1, Headsign: "Praia Brava"}
	if len(got.Directions) != 2 || got.Directions[0] != wantDirection {
		t.Errorf("Directions = %+v, esperado 2 começando por %+v", got.Directions, wantDirection)
	}

	// Os dois sentidos usam os mesmos 4 calendários: não podem vir duplicados.
	if len(got.Services) != 4 {
		t.Errorf("len(Services) = %d, esperado 4", len(got.Services))
	}
	if service := got.Services[0]; service.ID != 489690 || service.ValidFrom == nil || !service.Weekdays[time.Monday] || service.Weekdays[time.Sunday] {
		t.Errorf("Services[0] = %+v, esperado 489690, só dias úteis e com ValidFrom", service)
	}

	wantDeparture := domain.ScheduledDeparture{
		RouteID:              517296,
		DirectionID:          0,
		ServiceID:            489690,
		Departure:            6*time.Hour + 50*time.Minute,
		Arrival:              7*time.Hour + 18*time.Minute,
		WheelchairAccessible: true,
	}
	if len(got.Departures) != 12 || got.Departures[0] != wantDeparture {
		t.Errorf("Departures = %+v, esperado 12 começando por %+v", got.Departures, wantDeparture)
	}
}

func TestVehicles(t *testing.T) {
	direction := domain.Direction{TripID: 120459, RouteID: 38007, DirectionID: 1}
	client := newTestClient(t, "/vehicles", map[string]string{"trip_id": "120459"}, http.StatusOK, readTestdata(t, "vehicles.json"))

	got, err := client.Vehicles(t.Context(), direction)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len(Vehicles) = %d, esperado 3", len(got))
	}

	first := got[0]
	if first.VehicleID != "23357" || first.TripID != 120459 || first.RouteID != 38007 ||
		first.Latitude != -27.602233 || first.Longitude != -48.547975 || first.Heading != 140 ||
		first.DelaySeconds != -26 || first.PercentTravelled != 6 || first.ScheduledStart != 17*time.Hour+40*time.Minute ||
		first.StopSequence != 2 {
		t.Errorf("Vehicles()[0] = %+v, esperado os campos da fixture", first)
	}
	if local := first.PositionAt.In(client.location); local.Hour() != 17 || local.Minute() != 45 || local.Second() != 17 {
		t.Errorf("PositionAt = %v, esperado 17:45:17 local", local)
	}
}

func TestTripDetails(t *testing.T) {
	client := newTestClient(t, "/trip-details", map[string]string{"trip_id": "120459"}, http.StatusOK, readTestdata(t, "trip_details.json"))

	got, err := client.TripDetails(t.Context(), 120459)
	if err != nil {
		t.Fatal(err)
	}

	if got.TripID != 120459 || len(got.EncodedShape) < 100 {
		t.Errorf("TripDetails() = sentido %d, trajeto com %d caracteres; esperado 120459 com o trajeto real", got.TripID, len(got.EncodedShape))
	}
	wantStop := domain.Stop{ID: 13386890, Name: "TICEN - Plataforma A - Box 6 e 8", Latitude: -27.59835309, Longitude: -48.55357163}
	if len(got.Stops) != 4 || got.Stops[0] != wantStop {
		t.Errorf("Stops = %+v, esperado 4 começando por %+v", got.Stops, wantStop)
	}
	wantLast := domain.ItineraryStop{TripID: 120459, Sequence: 4, StopID: 15234713, ScheduledOffset: 2831 * time.Second}
	if len(got.Sequence) != 4 || got.Sequence[0].Sequence != 1 || got.Sequence[3] != wantLast {
		t.Errorf("Sequence = %+v, esperado 1..4 terminando em %+v", got.Sequence, wantLast)
	}
}

func TestVehiclesSkipsInvalidPositions(t *testing.T) {
	const valid = `{"vehicleId":"2","positionTime":"17:45:17","startTime":"17:40","lat":-27.6,"lng":-48.5}`
	testCases := []struct {
		name    string
		invalid string
	}{
		{"horário inválido", `{"vehicleId":"1","positionTime":"invalid","startTime":"17:40","lat":-27.6,"lng":-48.5}`},
		{"latitude fora da faixa", `{"vehicleId":"1","positionTime":"17:45:17","startTime":"17:40","lat":-127.6,"lng":-48.5}`},
		{"longitude fora da faixa", `{"vehicleId":"1","positionTime":"17:45:17","startTime":"17:40","lat":-27.6,"lng":-248.5}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			body := []byte("[" + testCase.invalid + "," + valid + "]")
			client := newTestClient(t, "/vehicles", nil, http.StatusOK, body)

			got, err := client.Vehicles(t.Context(), domain.Direction{TripID: 1})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].VehicleID != "2" {
				t.Errorf("Vehicles() = %+v, esperado só o veículo 2", got)
			}
		})
	}
}

func TestVehiclesEmpty(t *testing.T) {
	client := newTestClient(t, "/vehicles", nil, http.StatusOK, []byte(`[]`))

	got, err := client.Vehicles(t.Context(), domain.Direction{TripID: 1})
	if err != nil || len(got) != 0 {
		t.Errorf("Vehicles() = %v, %v; esperado vazio e sem erro", got, err)
	}
}

func TestResponseError(t *testing.T) {
	testCases := []struct {
		name   string
		status int
		body   string
	}{
		{"status diferente de 200", http.StatusBadRequest, `{"error":"A valid trip is required"}`},
		{"JSON inválido com status 200", http.StatusOK, `<html>manutenção</html>`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			client := newTestClient(t, "/vehicles", nil, testCase.status, []byte(testCase.body))

			_, err := client.Vehicles(t.Context(), domain.Direction{TripID: 1})

			var responseError *domain.ResponseError
			if !errors.As(err, &responseError) || responseError.StatusCode != testCase.status {
				t.Errorf("erro = %v, esperado *domain.ResponseError com status %d", err, testCase.status)
			}
		})
	}
}

func TestAlerts(t *testing.T) {
	client := newTestClient(t, "/alerts", nil, http.StatusOK, readTestdata(t, "alerts.json"))

	got, err := client.Alerts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len(Alerts()) = %d, esperado 2", len(got))
	}

	first := got[0]
	if first.ID != 16630 || first.Effect != "DETOUR" || first.Cause != "OTHER_CAUSE" ||
		first.Title != "Desvio de itinerário-( V-174)" || !slices.Equal(first.RouteIDs, []int64{176151}) {
		t.Errorf("Alerts()[0] = %+v, esperado os campos da fixture com o título sem espaço no fim", first)
	}
	if !first.ActiveFrom.Equal(time.UnixMilli(1796542141000)) || first.ActiveTo == nil || !first.ActiveTo.Equal(time.UnixMilli(1796714943000)) {
		t.Errorf("vigência = %v até %v, esperado os instantes da fixture", first.ActiveFrom, first.ActiveTo)
	}
}

func TestAlertsSkipsMalformedContent(t *testing.T) {
	body := []byte(`[
		{"alertId":1,"activeFrom":1796542141000,"content":{"PT":["PT"]}},
		{"alertId":2,"activeFrom":1796542141000,"content":{"PT":["PT","Desvio","Texto",""]}}
	]`)
	client := newTestClient(t, "/alerts", nil, http.StatusOK, body)

	got, err := client.Alerts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != 2 || got[0].ActiveTo != nil {
		t.Errorf("Alerts() = %+v, esperado só o alerta 2, sem fim de vigência", got)
	}
}
