// Package scheduler é o núcleo do coletor: decide qual sentido consultar e
// quando, respeitando um teto global de requisições (docs/ARCHITECTURE.md §4).
package scheduler

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/NatanKonig/floripa-bus/collector/internal/config"
	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

type API interface {
	Routes(ctx context.Context) ([]domain.Route, error)
	Timetable(ctx context.Context, routeID int64) (domain.Timetable, error)
	Vehicles(ctx context.Context, direction domain.Direction) ([]domain.VehiclePosition, error)
	TripDetails(ctx context.Context, tripID int64) (domain.Itinerary, error)
	Alerts(ctx context.Context) ([]domain.Alert, error)
}

type CatalogStore interface {
	SaveRoutes(ctx context.Context, routes []domain.Route) error
	SaveTimetable(ctx context.Context, timetable domain.Timetable) error
	SaveItinerary(ctx context.Context, itinerary domain.Itinerary) error
	SaveAlerts(ctx context.Context, alerts []domain.Alert) error
}

type ObservationStore interface {
	Save(ctx context.Context, polls []domain.Poll, positions []domain.VehiclePosition) (int64, error)
}

const (
	defaultFlushInterval = 5 * time.Second
	statsInterval        = time.Minute
	alertInterval        = 5 * time.Minute
)

type pollResult struct {
	state     *directionState
	poll      domain.Poll
	positions []domain.VehiclePosition
	err       error
}

type catalog struct {
	directions []domain.Direction
	schedule   domain.Schedule
}

type observation struct {
	poll      domain.Poll
	positions []domain.VehiclePosition
}

type Collector struct {
	api              API
	catalogStore     CatalogStore
	observationStore ObservationStore
	settings         config.Config
	location         *time.Location
	limiter          *rate.Limiter
	flushInterval    time.Duration

	// Pertencem só à goroutine do dispatch; nenhuma outra os acessa.
	queue     directionQueue
	scheduled map[int64]bool
	schedule  domain.Schedule

	jobs           chan *directionState
	results        chan pollResult
	observations   chan observation
	catalogUpdates chan catalog
	stats          stats
}

func New(api API, catalogStore CatalogStore, observationStore ObservationStore, settings config.Config, location *time.Location) *Collector {
	return &Collector{
		api:              api,
		catalogStore:     catalogStore,
		observationStore: observationStore,
		settings:         settings,
		location:         location,
		limiter:          rate.NewLimiter(rate.Limit(settings.RequestsPerSecond), 1),
		flushInterval:    defaultFlushInterval,
		scheduled:        map[int64]bool{},
		jobs:             make(chan *directionState),
		results:          make(chan pollResult),
		observations:     make(chan observation, 1024),
		catalogUpdates:   make(chan catalog),
	}
}

// Run coleta até o ctx ser cancelado e então grava o que estiver pendente.
func (collector *Collector) Run(ctx context.Context) error {
	loaded, err := collector.loadCatalog(ctx)
	if err != nil {
		return fmt.Errorf("carregar catálogo: %w", err)
	}
	collector.schedule = loaded.schedule
	collector.enqueue(loaded.directions)

	var writer, workers, background sync.WaitGroup
	writer.Go(collector.writeObservations)
	for range collector.settings.Workers {
		workers.Go(func() { collector.work(ctx) })
	}
	background.Go(func() { collector.refreshCatalogPeriodically(ctx, loaded.directions) })
	background.Go(func() { collector.pollAlertsPeriodically(ctx) })

	collector.dispatchUntilDone(ctx)

	workers.Wait()
	background.Wait()
	close(collector.observations)
	writer.Wait()
	return nil
}

func (collector *Collector) loadCatalog(ctx context.Context) (catalog, error) {
	if err := collector.limiter.Wait(ctx); err != nil {
		return catalog{}, err
	}
	routes, err := collector.api.Routes(ctx)
	if err != nil {
		return catalog{}, fmt.Errorf("buscar linhas: %w", err)
	}
	if err := collector.catalogStore.SaveRoutes(ctx, routes); err != nil {
		return catalog{}, err
	}

	var directions []domain.Direction
	var timetables []domain.Timetable
	for _, route := range routes {
		if err := collector.limiter.Wait(ctx); err != nil {
			return catalog{}, err
		}
		timetable, err := collector.api.Timetable(ctx, route.ID)
		if err != nil {
			slog.Warn("tabela horária indisponível; linha entra na próxima recarga do catálogo",
				"route", route.ShortName, "error", err)
			continue
		}
		if err := collector.catalogStore.SaveTimetable(ctx, timetable); err != nil {
			slog.Error("falha ao gravar tabela horária; linha entra na próxima recarga do catálogo",
				"route", route.ShortName, "error", err)
			continue
		}
		directions = append(directions, timetable.Directions...)
		timetables = append(timetables, timetable)
	}

	if len(directions) == 0 {
		return catalog{}, errors.New("nenhum sentido encontrado")
	}
	slog.Info("catálogo carregado", "routes", len(routes), "directions", len(directions))
	return catalog{directions: directions, schedule: domain.NewSchedule(timetables, collector.location)}, nil
}

// enqueue só adiciona sentidos novos. Um sentido que some da API continua
// na fila e é consultado no intervalo máximo: remover por causa de uma falha
// passageira deixaria a linha sem coleta até a próxima recarga.
func (collector *Collector) enqueue(directions []domain.Direction) {
	now := time.Now()
	for _, direction := range directions {
		if collector.scheduled[direction.TripID] {
			continue
		}
		collector.scheduled[direction.TripID] = true
		heap.Push(&collector.queue, &directionState{direction: direction, nextPollAt: now})
	}
}

// refreshCatalogPeriodically carrega os itinerários logo no início (fora da
// carga inicial, para a coleta de posições não esperar por eles) e depois
// recarrega catálogo e itinerários a cada CATALOG_REFRESH.
func (collector *Collector) refreshCatalogPeriodically(ctx context.Context, directions []domain.Direction) {
	collector.loadItineraries(ctx, directions)

	ticker := time.NewTicker(collector.settings.CatalogRefresh)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refreshed, err := collector.loadCatalog(ctx)
			if err != nil {
				slog.Error("falha ao recarregar catálogo; mantendo o atual", "error", err)
				continue
			}
			select {
			case collector.catalogUpdates <- refreshed:
			case <-ctx.Done():
				return
			}
			collector.loadItineraries(ctx, refreshed.directions)
		}
	}
}

func (collector *Collector) loadItineraries(ctx context.Context, directions []domain.Direction) {
	saved, stopVisits := 0, 0
	for _, direction := range directions {
		if err := collector.limiter.Wait(ctx); err != nil {
			return
		}
		itinerary, err := collector.api.TripDetails(ctx, direction.TripID)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("itinerário indisponível", "trip_id", direction.TripID, "error", err)
			continue
		}
		if err := collector.catalogStore.SaveItinerary(ctx, itinerary); err != nil {
			slog.Error("falha ao gravar itinerário", "trip_id", direction.TripID, "error", err)
			continue
		}
		saved++
		stopVisits += len(itinerary.Sequence)
	}
	slog.Info("itinerários carregados", "directions", saved, "of", len(directions), "stop_visits", stopVisits)
}

func (collector *Collector) pollAlertsPeriodically(ctx context.Context) {
	ticker := time.NewTicker(alertInterval)
	defer ticker.Stop()

	for {
		collector.pollAlerts(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (collector *Collector) pollAlerts(ctx context.Context) {
	if err := collector.limiter.Wait(ctx); err != nil {
		return
	}
	alerts, err := collector.api.Alerts(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("alertas indisponíveis", "error", err)
		}
		return
	}
	if err := collector.catalogStore.SaveAlerts(ctx, alerts); err != nil {
		slog.Error("falha ao gravar alertas", "error", err)
		return
	}
	slog.Debug("alertas salvos", "alerts", len(alerts))
}

// dispatchUntilDone é o único dono da fila. Um canal nil desabilita o seu
// case no select: assim jobs só é oferecido quando há sentido vencido e o
// timer só existe quando há o que esperar.
func (collector *Collector) dispatchUntilDone(ctx context.Context) {
	statsTicker := time.NewTicker(statsInterval)
	defer statsTicker.Stop()

	for {
		var jobs chan *directionState
		var wakeUp <-chan time.Time
		next := collector.queue.peek()
		if next != nil {
			if wait := time.Until(next.nextPollAt); wait <= 0 {
				jobs = collector.jobs
			} else {
				wakeUp = time.After(wait)
			}
		}

		select {
		case <-ctx.Done():
			return
		case jobs <- next:
			heap.Pop(&collector.queue)
		case result := <-collector.results:
			collector.handleResult(result)
		case refreshed := <-collector.catalogUpdates:
			collector.schedule = refreshed.schedule
			collector.enqueue(refreshed.directions)
		case <-wakeUp:
		case <-statsTicker.C:
			collector.reportStats(ctx)
		}
	}
}

func (collector *Collector) work(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case state := <-collector.jobs:
			result, ok := collector.poll(ctx, state)
			if !ok {
				return
			}
			select {
			case collector.results <- result:
			case <-ctx.Done():
				return
			}
		}
	}
}

// poll devolve ok=false quando o ctx foi cancelado: consulta interrompida
// pelo desligamento não é registrada como falha da API.
func (collector *Collector) poll(ctx context.Context, state *directionState) (pollResult, bool) {
	if err := collector.limiter.Wait(ctx); err != nil {
		return pollResult{}, false
	}

	startedAt := time.Now()
	positions, err := collector.api.Vehicles(ctx, state.direction)
	if ctx.Err() != nil {
		return pollResult{}, false
	}

	poll := domain.Poll{
		PolledAt:     startedAt,
		TripID:       state.direction.TripID,
		HTTPStatus:   http.StatusOK,
		VehicleCount: len(positions),
		Latency:      time.Since(startedAt),
	}
	if err != nil {
		var responseError *domain.ResponseError
		if errors.As(err, &responseError) {
			poll.HTTPStatus = responseError.StatusCode
		} else {
			poll.HTTPStatus = 0
		}
	}
	return pollResult{state: state, poll: poll, positions: positions, err: err}, true
}

func (collector *Collector) handleResult(result pollResult) {
	state := result.state
	now := time.Now()
	vehicleCount := len(result.positions)

	collector.stats.polls.Add(1)
	collector.stats.positionsReceived.Add(int64(vehicleCount))
	if result.err != nil {
		collector.stats.pollErrors.Add(1)
		slog.Warn("falha ao consultar sentido", "trip_id", state.direction.TripID, "error", result.err)
	}

	if vehicleCount > 0 && state.emptyStreak == 0 && !state.lastPolledAt.IsZero() {
		collector.stats.recordActiveInterval(result.poll.PolledAt.Sub(state.lastPolledAt))
	}
	departurePassed := !state.nextDeparture.IsZero() && !now.Before(state.nextDeparture)
	state.emptyStreak = nextEmptyStreak(state.emptyStreak, vehicleCount, departurePassed)
	state.lastPolledAt = result.poll.PolledAt
	var expectedFrom time.Time
	state.nextDeparture = time.Time{}
	if vehicleCount == 0 {
		expectedFrom = collector.schedule.ExpectedFrom(state.direction, now)
		state.nextDeparture = collector.schedule.NextDeparture(state.direction, now)
	}
	state.nextPollAt = nextPollAt(now, vehicleCount, state.emptyStreak, expectedFrom, state.nextDeparture, collector.settings)
	heap.Push(&collector.queue, state)

	collector.observations <- observation{poll: result.poll, positions: result.positions}
}
