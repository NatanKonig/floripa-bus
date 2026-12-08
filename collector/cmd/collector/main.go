// Comando collector: coleta 24/7 as posições dos ônibus de Florianópolis.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // embute o banco de fusos: a imagem distroless não tem /usr/share/zoneinfo

	"github.com/NatanKonig/floripa-bus/collector/internal/config"
	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
	"github.com/NatanKonig/floripa-bus/collector/internal/mobilibus"
	"github.com/NatanKonig/floripa-bus/collector/internal/postgres"
	"github.com/NatanKonig/floripa-bus/collector/internal/scheduler"
)

func main() {
	if err := run(); err != nil {
		slog.Error("coletor encerrado com erro", "error", err)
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

	applied, err := postgres.Migrate(ctx, database)
	if err != nil {
		return err
	}
	slog.Info("banco pronto", "migrations_applied", applied)

	location, err := time.LoadLocation(domain.TimeZone)
	if err != nil {
		return err
	}

	client, err := mobilibus.NewClient(settings.MobilibusBaseURL, settings.ProjectID)
	if err != nil {
		return err
	}

	collector := scheduler.New(
		client,
		postgres.NewCatalogRepository(database),
		postgres.NewObservationRepository(database),
		settings,
		location,
	)
	slog.Info("coletor iniciado",
		"requests_per_second", settings.RequestsPerSecond,
		"workers", settings.Workers,
		"active_interval", settings.ActiveInterval,
		"idle_max", settings.IdleMax)

	err = collector.Run(ctx)
	slog.Info("coletor encerrado")
	return err
}
