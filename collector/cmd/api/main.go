// Comando api: serve ao mapa a posição atual dos ônibus, lida do banco (D16).
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // a imagem final não tem o banco de fusos do sistema

	"github.com/NatanKonig/floripa-bus/collector/internal/config"
	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
	"github.com/NatanKonig/floripa-bus/collector/internal/postgres"
)

const (
	liveWindow  = 5 * time.Minute
	historyDays = 22
)

func main() {
	if err := run(); err != nil {
		slog.Error("api encerrada com erro", "error", err)
		os.Exit(1)
	}
}

func run() error {
	settings, err := config.Load()
	if err != nil {
		return err
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: settings.LogLevel})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := postgres.Open(settings.DatabaseURL)
	if err != nil {
		return err
	}
	repository := postgres.NewLiveRepository(database)

	network, err := repository.Network(ctx)
	if err != nil {
		return err
	}
	networkJSON, err := json.Marshal(network)
	if err != nil {
		return err
	}
	timetable, err := repository.Timetable(ctx)
	if err != nil {
		return err
	}
	location, err := time.LoadLocation(domain.TimeZone)
	if err != nil {
		return err
	}
	schedule := domain.NewSchedule([]domain.Timetable{timetable}, location)
	slog.Info("catálogo carregado", "directions", len(network.Directions), "bytes", len(networkJSON))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/network", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("Cache-Control", "max-age=3600")
		_, _ = writer.Write(networkJSON)
	})
	mux.HandleFunc("GET /api/live", func(writer http.ResponseWriter, request *http.Request) {
		vehicles, err := repository.Live(request.Context(), time.Now().Add(-liveWindow))
		if err != nil {
			slog.Error("ler posições", "error", err)
			http.Error(writer, "erro ao ler posições", http.StatusInternalServerError)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(writer).Encode(vehicles)
	})

	var coverage struct {
		sync.Mutex
		today string
		hours map[string]int
	}
	// Dia passado não muda: a cobertura é lida uma vez por dia local, não a cada pedido.
	collectedHours := func(ctx context.Context, days []time.Time) (map[string]int, error) {
		coverage.Lock()
		defer coverage.Unlock()
		today := days[len(days)-1].Format(time.DateOnly)
		if coverage.today != today {
			hours, err := repository.CollectedHours(ctx, days[0], days[len(days)-1].AddDate(0, 0, 1))
			if err != nil {
				return nil, err
			}
			coverage.today, coverage.hours = today, hours
		}
		return coverage.hours, nil
	}

	mux.HandleFunc("GET /api/routes/{routeId}/history", func(writer http.ResponseWriter, request *http.Request) {
		routeID, err := strconv.ParseInt(request.PathValue("routeId"), 10, 64)
		if err != nil {
			http.Error(writer, "linha inválida", http.StatusBadRequest)
			return
		}
		days := domain.LastDays(time.Now().In(location), historyDays)
		metrics, err := repository.RouteHistory(request.Context(), routeID, days[0], days[len(days)-1].AddDate(0, 0, 1))
		if err != nil {
			slog.Error("ler histórico", "route", routeID, "error", err)
			http.Error(writer, "erro ao ler histórico", http.StatusInternalServerError)
			return
		}
		hours, err := collectedHours(request.Context(), days)
		if err != nil {
			slog.Error("ler cobertura", "error", err)
			http.Error(writer, "erro ao ler histórico", http.StatusInternalServerError)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("Cache-Control", "max-age=60")
		_ = json.NewEncoder(writer).Encode(domain.BuildHistory(metrics, days, hours, func(day time.Time) ([24]int, *time.Time) {
			return schedule.DeparturesByHour(routeID, day), schedule.TimetableSince(routeID, day)
		}))
	})

	server := &http.Server{Addr: settings.APIAddress, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	serverErrors := make(chan error, 1)
	go func() { serverErrors <- server.ListenAndServe() }()
	slog.Info("api iniciada", "address", settings.APIAddress)

	select {
	case err := <-serverErrors:
		return err
	case <-ctx.Done():
	}
	shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownContext); err != nil {
		return err
	}
	slog.Info("api encerrada")
	return nil
}
