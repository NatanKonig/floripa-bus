// Comando collector: coleta 24/7 as posições dos ônibus de Florianópolis.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata" // embute o banco de fusos: a imagem distroless não tem /usr/share/zoneinfo

	"github.com/NatanKonig/floripa-bus/collector/internal/config"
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

	// Ctrl+C ou SIGTERM (docker stop) cancelam o ctx e o coletor desliga limpo.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := postgres.Open(ctx, settings.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := postgres.Migrate(ctx, pool)
	if err != nil {
		return err
	}
	slog.Info("banco pronto", "migrations_applied", applied)

	client, err := mobilibus.NewClient(settings.MobilibusBaseURL, settings.ProjectID)
	if err != nil {
		return err
	}

	collector := scheduler.New(
		client,
		postgres.NewCatalogRepository(pool),
		postgres.NewObservationRepository(pool),
		settings,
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
