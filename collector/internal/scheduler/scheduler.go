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
	"github.com/NatanKonig/floripa-bus/collector/internal/mobilibus"
)

type API interface {
	Routes(ctx context.Context) ([]domain.Route, error)
	Timetable(ctx context.Context, routeID int64) (domain.Timetable, error)
	Vehicles(ctx context.Context, direction domain.Direction) ([]domain.VehiclePosition, error)
	TripDetails(ctx context.Context, tripID int64) (domain.Itinerary, error)
}

type CatalogStore interface {
	SaveRoutes(ctx context.Context, routes []domain.Route) error
	SaveTimetable(ctx context.Context, timetable domain.Timetable) error
	SaveItinerary(ctx context.Context, itinerary domain.Itinerary) error
}

type ObservationStore interface {
	Save(ctx context.Context, polls []domain.Poll, positions []domain.VehiclePosition) (int64, error)
}

const (
	defaultFlushInterval = 5 * time.Second
	statsInterval        = time.Minute
)

type pollResult struct {
	state     *directionState
	poll      domain.Poll
	positions []domain.VehiclePosition
	err       error
}

type observation struct {
	poll      domain.Poll
	positions []domain.VehiclePosition
}

type Service struct {
	api              API
	catalogStore     CatalogStore
	observationStore ObservationStore
	settings         config.Config
	limiter          *rate.Limiter
	flushInterval    time.Duration

	// Pertencem só à goroutine do dispatch; nenhuma outra os acessa.
	queue     directionQueue
	scheduled map[int64]bool

	jobs           chan *directionState
	results        chan pollResult
	observations   chan observation
	catalogUpdates chan []domain.Direction
	stats          stats
}

func New(api API, catalogStore CatalogStore, observationStore ObservationStore, settings config.Config) *Service {
	return &Service{
		api:              api,
		catalogStore:     catalogStore,
		observationStore: observationStore,
		settings:         settings,
		limiter:          rate.NewLimiter(rate.Limit(settings.RequestsPerSecond), 1),
		flushInterval:    defaultFlushInterval,
		scheduled:        map[int64]bool{},
		jobs:             make(chan *directionState),
		results:          make(chan pollResult),
		observations:     make(chan observation, 1024),
		catalogUpdates:   make(chan []domain.Direction),
	}
}

// Run coleta até o ctx ser cancelado e então grava o que estiver pendente.
func (service *Service) Run(ctx context.Context) error {
	directions, err := service.loadCatalog(ctx)
	if err != nil {
		return fmt.Errorf("carregar catálogo: %w", err)
	}
	service.schedule(directions)

	var writer, workers sync.WaitGroup
	writer.Go(service.writeObservations)
	for range service.settings.Workers {
		workers.Go(func() { service.work(ctx) })
	}
	go service.refreshCatalogPeriodically(ctx, directions)

	service.dispatchUntilDone(ctx)

	workers.Wait()
	close(service.observations)
	writer.Wait()
	return nil
}

func (service *Service) loadCatalog(ctx context.Context) ([]domain.Direction, error) {
	if err := service.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	routes, err := service.api.Routes(ctx)
	if err != nil {
		return nil, fmt.Errorf("buscar linhas: %w", err)
	}
	if err := service.catalogStore.SaveRoutes(ctx, routes); err != nil {
		return nil, err
	}

	var directions []domain.Direction
	for _, route := range routes {
		if err := service.limiter.Wait(ctx); err != nil {
			return nil, err
		}
		timetable, err := service.api.Timetable(ctx, route.ID)
		if err != nil {
			slog.Warn("tabela horária indisponível; linha entra na próxima recarga do catálogo",
				"route", route.ShortName, "error", err)
			continue
		}
		if err := service.catalogStore.SaveTimetable(ctx, timetable); err != nil {
			return nil, err
		}
		directions = append(directions, timetable.Directions...)
	}

	if len(directions) == 0 {
		return nil, errors.New("nenhum sentido encontrado")
	}
	slog.Info("catálogo carregado", "routes", len(routes), "directions", len(directions))
	return directions, nil
}

// schedule só adiciona sentidos novos. Um sentido que some da API continua
// na fila e é consultado no intervalo máximo: remover por causa de uma falha
// passageira deixaria a linha sem coleta até a próxima recarga.
func (service *Service) schedule(directions []domain.Direction) {
	now := time.Now()
	for _, direction := range directions {
		if service.scheduled[direction.TripID] {
			continue
		}
		service.scheduled[direction.TripID] = true
		heap.Push(&service.queue, &directionState{direction: direction, nextPollAt: now})
	}
}

// refreshCatalogPeriodically carrega os itinerários logo no início (fora da
// carga inicial, para a coleta de posições não esperar por eles) e depois
// recarrega catálogo e itinerários a cada CATALOG_REFRESH.
func (service *Service) refreshCatalogPeriodically(ctx context.Context, directions []domain.Direction) {
	service.loadItineraries(ctx, directions)

	ticker := time.NewTicker(service.settings.CatalogRefresh)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refreshed, err := service.loadCatalog(ctx)
			if err != nil {
				slog.Error("falha ao recarregar catálogo; mantendo o atual", "error", err)
				continue
			}
			select {
			case service.catalogUpdates <- refreshed:
			case <-ctx.Done():
				return
			}
			service.loadItineraries(ctx, refreshed)
		}
	}
}

func (service *Service) loadItineraries(ctx context.Context, directions []domain.Direction) {
	saved, stopVisits := 0, 0
	for _, direction := range directions {
		if err := service.limiter.Wait(ctx); err != nil {
			return
		}
		itinerary, err := service.api.TripDetails(ctx, direction.TripID)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("itinerário indisponível", "trip_id", direction.TripID, "error", err)
			continue
		}
		if err := service.catalogStore.SaveItinerary(ctx, itinerary); err != nil {
			slog.Error("falha ao gravar itinerário", "trip_id", direction.TripID, "error", err)
			continue
		}
		saved++
		stopVisits += len(itinerary.Sequence)
	}
	slog.Info("itinerários carregados", "directions", saved, "of", len(directions), "stop_visits", stopVisits)
}

// dispatchUntilDone é o único dono da fila. Um canal nil desabilita o seu
// case no select: assim jobs só é oferecido quando há sentido vencido e o
// timer só existe quando há o que esperar.
func (service *Service) dispatchUntilDone(ctx context.Context) {
	statsTicker := time.NewTicker(statsInterval)
	defer statsTicker.Stop()

	for {
		var jobs chan *directionState
		var wakeUp <-chan time.Time
		next := service.queue.peek()
		if next != nil {
			if wait := time.Until(next.nextPollAt); wait <= 0 {
				jobs = service.jobs
			} else {
				wakeUp = time.After(wait)
			}
		}

		select {
		case <-ctx.Done():
			return
		case jobs <- next:
			heap.Pop(&service.queue)
		case result := <-service.results:
			service.handleResult(result)
		case directions := <-service.catalogUpdates:
			service.schedule(directions)
		case <-wakeUp:
		case <-statsTicker.C:
			service.reportStats(ctx)
		}
	}
}

func (service *Service) work(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case state := <-service.jobs:
			result, ok := service.poll(ctx, state)
			if !ok {
				return
			}
			select {
			case service.results <- result:
			case <-ctx.Done():
				return
			}
		}
	}
}

// poll devolve ok=false quando o ctx foi cancelado: consulta interrompida
// pelo desligamento não é registrada como falha da API.
func (service *Service) poll(ctx context.Context, state *directionState) (pollResult, bool) {
	if err := service.limiter.Wait(ctx); err != nil {
		return pollResult{}, false
	}

	startedAt := time.Now()
	positions, err := service.api.Vehicles(ctx, state.direction)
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
		var statusError *mobilibus.StatusError
		if errors.As(err, &statusError) {
			poll.HTTPStatus = statusError.StatusCode
		} else {
			poll.HTTPStatus = 0
		}
	}
	return pollResult{state: state, poll: poll, positions: positions, err: err}, true
}

func (service *Service) handleResult(result pollResult) {
	state := result.state
	now := time.Now()
	vehicleCount := len(result.positions)

	service.stats.polls.Add(1)
	service.stats.positionsReceived.Add(int64(vehicleCount))
	if result.err != nil {
		service.stats.pollErrors.Add(1)
		slog.Warn("falha ao consultar sentido", "trip_id", state.direction.TripID, "error", result.err)
	}

	if vehicleCount > 0 {
		if state.emptyStreak == 0 && !state.lastPolledAt.IsZero() {
			service.stats.recordActiveInterval(result.poll.PolledAt.Sub(state.lastPolledAt))
		}
		state.emptyStreak = 0
	} else {
		state.emptyStreak++
	}
	state.lastPolledAt = result.poll.PolledAt
	state.nextPollAt = now.Add(nextInterval(vehicleCount, state.emptyStreak, service.settings))
	heap.Push(&service.queue, state)

	service.observations <- observation{poll: result.poll, positions: result.positions}
}
