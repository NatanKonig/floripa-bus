package scheduler

import (
	"container/heap"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/NatanKonig/floripa-bus/collector/internal/config"
	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

const (
	activeTripID     = 10
	idleTripID       = 20
	otherRouteTripID = 30
)

// fakeAPI tem duas linhas. A linha 1 tem um sentido sempre com ônibus e outro
// sempre vazio; a linha 2 tem um sentido sempre vazio. Toda partida vai de 00:00
// a 24:00, então os sentidos vazios estão sempre dentro da janela da tabela,
// exceto a linha 2 quando routeWithoutDepartures.
type fakeAPI struct {
	mutex                  sync.Mutex
	calls                  map[int64]int
	routeWithoutDepartures bool
}

func (api *fakeAPI) Routes(context.Context) ([]domain.Route, error) {
	return []domain.Route{{ID: 1, ShortName: "138"}, {ID: 2, ShortName: "210"}}, nil
}

func (api *fakeAPI) Timetable(_ context.Context, routeID int64) (domain.Timetable, error) {
	everyDay := []domain.Service{{ID: 1, Weekdays: [7]bool{true, true, true, true, true, true, true}}}
	allDay := func(directionID int16) domain.ScheduledDeparture {
		return domain.ScheduledDeparture{RouteID: routeID, DirectionID: directionID, ServiceID: 1, Arrival: 24 * time.Hour}
	}
	if routeID == 2 {
		timetable := domain.Timetable{Directions: []domain.Direction{{TripID: otherRouteTripID, RouteID: 2}}}
		if !api.routeWithoutDepartures {
			timetable.Services = everyDay
			timetable.Departures = []domain.ScheduledDeparture{allDay(0)}
		}
		return timetable, nil
	}
	return domain.Timetable{
		Directions: []domain.Direction{
			{TripID: activeTripID, RouteID: 1, DirectionID: 0},
			{TripID: idleTripID, RouteID: 1, DirectionID: 1},
		},
		Services:   everyDay,
		Departures: []domain.ScheduledDeparture{allDay(0), allDay(1)},
	}, nil
}

func (api *fakeAPI) Vehicles(_ context.Context, direction domain.Direction) ([]domain.VehiclePosition, error) {
	api.mutex.Lock()
	api.calls[direction.TripID]++
	api.mutex.Unlock()

	if direction.TripID != activeTripID {
		return nil, nil
	}
	return []domain.VehiclePosition{{VehicleID: "1", TripID: direction.TripID, PositionAt: time.Now()}}, nil
}

func (api *fakeAPI) callsFor(tripID int64) int {
	api.mutex.Lock()
	defer api.mutex.Unlock()
	return api.calls[tripID]
}

func (api *fakeAPI) totalCalls() int {
	api.mutex.Lock()
	defer api.mutex.Unlock()
	total := 0
	for _, calls := range api.calls {
		total += calls
	}
	return total
}

func (api *fakeAPI) Alerts(context.Context) ([]domain.Alert, error) {
	return []domain.Alert{{ID: 1, RouteIDs: []int64{1}}}, nil
}

func (api *fakeAPI) TripDetails(_ context.Context, tripID int64) (domain.Itinerary, error) {
	return domain.Itinerary{TripID: tripID, Sequence: []domain.ItineraryStop{{TripID: tripID, Sequence: 1, StopID: 1}}}, nil
}

// fakeCatalogStore falha ao gravar a tabela horária de failingRouteID.
type fakeCatalogStore struct {
	mutex          sync.Mutex
	itineraries    map[int64]bool
	alerts         map[int64]bool
	failingRouteID int64
}

func (*fakeCatalogStore) SaveRoutes(context.Context, []domain.Route) error { return nil }
func (store *fakeCatalogStore) SaveTimetable(_ context.Context, timetable domain.Timetable) error {
	if len(timetable.Directions) > 0 && timetable.Directions[0].RouteID == store.failingRouteID {
		return errors.New("banco recusou a tabela horária")
	}
	return nil
}

func (store *fakeCatalogStore) SaveItinerary(_ context.Context, itinerary domain.Itinerary) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.itineraries[itinerary.TripID] = true
	return nil
}

func (store *fakeCatalogStore) SaveAlerts(_ context.Context, alerts []domain.Alert) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	for _, alert := range alerts {
		store.alerts[alert.ID] = true
	}
	return nil
}

func newFakeCatalogStore() *fakeCatalogStore {
	return &fakeCatalogStore{itineraries: map[int64]bool{}, alerts: map[int64]bool{}}
}

// fakeObservationStore falha as primeiras failures gravações, como um banco fora do ar.
type fakeObservationStore struct {
	mutex     sync.Mutex
	failures  int
	polls     []domain.Poll
	positions []domain.VehiclePosition
}

func (store *fakeObservationStore) Save(_ context.Context, polls []domain.Poll, positions []domain.VehiclePosition) (int64, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if store.failures > 0 {
		store.failures--
		return 0, errors.New("banco indisponível")
	}
	store.polls = append(store.polls, polls...)
	store.positions = append(store.positions, positions...)
	return int64(len(positions)), nil
}

func testSettings() config.Config {
	return config.Config{
		RequestsPerSecond: 1000,
		Workers:           2,
		ActiveInterval:    10 * time.Millisecond,
		IdleMin:           50 * time.Millisecond,
		IdleMax:           100 * time.Millisecond,
		CatalogRefresh:    time.Hour,
	}
}

func runFor(t *testing.T, collector *Collector, duration time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), duration)
	defer cancel()
	if err := collector.Run(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRunPollsActiveDirectionsMoreOften(t *testing.T) {
	api := &fakeAPI{calls: map[int64]int{}}
	store := &fakeObservationStore{}
	collector := New(api, newFakeCatalogStore(), store, testSettings(), time.UTC)
	collector.flushInterval = 20 * time.Millisecond

	runFor(t, collector, 500*time.Millisecond)

	active, idle := api.callsFor(activeTripID), api.callsFor(idleTripID)
	if active < 3*idle {
		t.Errorf("consultas do ativo = %d, do vazio = %d; esperado o ativo bem mais frequente", active, idle)
	}
	if idle < 2 {
		t.Errorf("consultas do sentido vazio = %d, esperado ao menos 2 (nunca é abandonado)", idle)
	}

	// Consultas interrompidas pelo desligamento não são gravadas: no máximo uma por worker.
	if saved, made := len(store.polls), api.totalCalls(); saved < made-collector.settings.Workers || saved > made {
		t.Errorf("polls gravados = %d, esperado entre %d e %d", saved, made-collector.settings.Workers, made)
	}
}

func TestRunWaitsForTimetableWhenDirectionHasNoDepartures(t *testing.T) {
	api := &fakeAPI{calls: map[int64]int{}, routeWithoutDepartures: true}
	collector := New(api, newFakeCatalogStore(), &fakeObservationStore{}, testSettings(), time.UTC)

	runFor(t, collector, 400*time.Millisecond)

	if got := api.callsFor(otherRouteTripID); got != 1 {
		t.Errorf("consultas do sentido sem partidas = %d, esperado 1 (só a do boot)", got)
	}
	if got := api.callsFor(idleTripID); got < 2 {
		t.Errorf("consultas do sentido vazio com partidas = %d, esperado ao menos 2", got)
	}
}

func TestRunKeepsObservationsWhileDatabaseIsDown(t *testing.T) {
	api := &fakeAPI{calls: map[int64]int{}}
	store := &fakeObservationStore{failures: 5}
	collector := New(api, newFakeCatalogStore(), store, testSettings(), time.UTC)
	collector.flushInterval = 20 * time.Millisecond

	runFor(t, collector, 400*time.Millisecond)

	made := api.totalCalls()
	if saved := len(store.polls); saved < made-collector.settings.Workers {
		t.Errorf("polls gravados = %d, esperado ao menos %d (nada se perde quando o banco volta)", saved, made-collector.settings.Workers)
	}
}

func TestNextInterval(t *testing.T) {
	settings := config.Config{ActiveInterval: 20 * time.Second, IdleMin: time.Minute, IdleMax: 5 * time.Minute}
	testCases := []struct {
		name         string
		vehicleCount int
		emptyStreak  int
		want         time.Duration
	}{
		{"com ônibus", 2, 0, 20 * time.Second},
		{"primeira vez vazio", 0, 1, time.Minute},
		{"segunda vez vazio", 0, 2, 2 * time.Minute},
		{"terceira vez vazio", 0, 3, 4 * time.Minute},
		{"teto", 0, 4, 5 * time.Minute},
		{"muito tempo vazio", 0, 100, 5 * time.Minute},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := nextInterval(testCase.vehicleCount, testCase.emptyStreak, settings); got != testCase.want {
				t.Errorf("nextInterval(%d, %d) = %v, esperado %v", testCase.vehicleCount, testCase.emptyStreak, got, testCase.want)
			}
		})
	}
}

func TestNextPollAt(t *testing.T) {
	settings := config.Config{ActiveInterval: 20 * time.Second, IdleMin: time.Minute, IdleMax: 5 * time.Minute}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	testCases := []struct {
		name          string
		vehicleCount  int
		emptyStreak   int
		expectedFrom  time.Time
		nextDeparture time.Time
		want          time.Time
	}{
		{"com ônibus ignora a tabela", 2, 0, time.Time{}, now.Add(time.Minute), now.Add(20 * time.Second)},
		{"vazio dentro da janela", 0, 1, now, time.Time{}, now.Add(time.Minute)},
		{"vazio com janela em 10 min", 0, 1, now.Add(10 * time.Minute), time.Time{}, now.Add(10 * time.Minute)},
		{"vazio com janela daqui a horas", 0, 1, now.Add(3 * time.Hour), time.Time{}, now.Add(safetyInterval)},
		{"vazio sem janela", 0, 1, time.Time{}, time.Time{}, now.Add(safetyInterval)},
		{"partida antes do fim do backoff", 0, 4, now, now.Add(2 * time.Minute), now.Add(3 * time.Minute)},
		{"partida depois do backoff", 0, 4, now, now.Add(10 * time.Minute), now.Add(5 * time.Minute)},
		{"fora da janela, a janela vem antes da partida", 0, 1, now.Add(10 * time.Minute), now.Add(25 * time.Minute), now.Add(10 * time.Minute)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := nextPollAt(now, testCase.vehicleCount, testCase.emptyStreak, testCase.expectedFrom, testCase.nextDeparture, settings)
			if !got.Equal(testCase.want) {
				t.Errorf("nextPollAt(%v, %v) = +%v, esperado +%v", testCase.expectedFrom, testCase.nextDeparture, got.Sub(now), testCase.want.Sub(now))
			}
		})
	}
}

func TestNextEmptyStreak(t *testing.T) {
	testCases := []struct {
		name            string
		emptyStreak     int
		vehicleCount    int
		departurePassed bool
		want            int
	}{
		{"com ônibus zera", 3, 2, true, 0},
		{"vazio depois de uma partida recomeça", 4, 0, true, 1},
		{"vazio sem partida soma", 4, 0, false, 5},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := nextEmptyStreak(testCase.emptyStreak, testCase.vehicleCount, testCase.departurePassed); got != testCase.want {
				t.Errorf("nextEmptyStreak = %v, esperado %v", got, testCase.want)
			}
		})
	}
}

func TestDirectionQueueOrder(t *testing.T) {
	now := time.Now()
	var queue directionQueue
	for _, offset := range []time.Duration{3 * time.Second, time.Second, 2 * time.Second} {
		heap.Push(&queue, &directionState{nextPollAt: now.Add(offset)})
	}

	for _, want := range []time.Duration{time.Second, 2 * time.Second, 3 * time.Second} {
		if got := heap.Pop(&queue).(*directionState).nextPollAt.Sub(now); got != want {
			t.Errorf("Pop() = +%v, esperado +%v", got, want)
		}
	}
}

func TestRunLoadsItinerariesAndAlertsWithoutBlockingPolls(t *testing.T) {
	api := &fakeAPI{calls: map[int64]int{}}
	catalogStore := newFakeCatalogStore()
	collector := New(api, catalogStore, &fakeObservationStore{}, testSettings(), time.UTC)

	runFor(t, collector, 200*time.Millisecond)

	catalogStore.mutex.Lock()
	defer catalogStore.mutex.Unlock()
	if !catalogStore.itineraries[activeTripID] || !catalogStore.itineraries[idleTripID] {
		t.Errorf("itinerários salvos = %v, esperado os dois sentidos", catalogStore.itineraries)
	}
	if !catalogStore.alerts[1] {
		t.Errorf("alertas salvos = %v, esperado o alerta 1", catalogStore.alerts)
	}
	if api.callsFor(activeTripID) == 0 {
		t.Error("consultas de posição = 0, esperado coletar enquanto os itinerários carregam")
	}
}

func TestLoadCatalogSkipsRouteThatFailsToSave(t *testing.T) {
	catalogStore := newFakeCatalogStore()
	catalogStore.failingRouteID = 2
	collector := New(&fakeAPI{calls: map[int64]int{}}, catalogStore, &fakeObservationStore{}, testSettings(), time.UTC)

	loaded, err := collector.loadCatalog(t.Context())
	if err != nil {
		t.Fatalf("loadCatalog() = %v, esperado seguir sem a linha que falhou", err)
	}
	if got := loaded.directions; len(got) != 2 || got[0].RouteID != 1 || got[1].RouteID != 1 {
		t.Errorf("loadCatalog() = %+v, esperado só os 2 sentidos da linha 1", got)
	}
}
