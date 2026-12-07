package scheduler

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"
)

const healthcheckTimeout = 10 * time.Second

type stats struct {
	polls                atomic.Int64
	pollErrors           atomic.Int64
	positionsReceived    atomic.Int64
	positionsInserted    atomic.Int64
	activeIntervalTotal  atomic.Int64
	activeIntervalsCount atomic.Int64
}

func (statistics *stats) recordActiveInterval(interval time.Duration) {
	statistics.activeIntervalTotal.Add(int64(interval))
	statistics.activeIntervalsCount.Add(1)
}

// reportStats registra os números do último minuto e avisa o healthchecks.io
// se houve pelo menos uma consulta bem-sucedida. Se os avisos param, o
// healthchecks.io dispara o alerta.
func (collector *Collector) reportStats(ctx context.Context) {
	polls := collector.stats.polls.Swap(0)
	pollErrors := collector.stats.pollErrors.Swap(0)
	received := collector.stats.positionsReceived.Swap(0)
	inserted := collector.stats.positionsInserted.Swap(0)
	intervalTotal := collector.stats.activeIntervalTotal.Swap(0)
	intervalsCount := collector.stats.activeIntervalsCount.Swap(0)

	var averageActiveInterval time.Duration
	if intervalsCount > 0 {
		averageActiveInterval = time.Duration(intervalTotal / intervalsCount).Round(time.Second)
	}
	activeDirections := 0
	for _, state := range collector.queue {
		if state.emptyStreak == 0 && !state.lastPolledAt.IsZero() {
			activeDirections++
		}
	}

	slog.Info("coleta no último minuto",
		"requests_per_second", float64(polls)/statsInterval.Seconds(),
		"polls", polls,
		"errors", pollErrors,
		"active_directions", activeDirections,
		"average_active_interval", averageActiveInterval,
		"positions_received", received,
		"positions_inserted", inserted,
	)

	if collector.settings.HealthcheckURL != "" && polls > pollErrors {
		go collector.pingHealthcheck(ctx)
	}
}

func (collector *Collector) pingHealthcheck(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, healthcheckTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, collector.settings.HealthcheckURL, http.NoBody)
	if err != nil {
		slog.Error("healthcheck: URL inválida", "error", err)
		return
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		slog.Warn("healthcheck: ping falhou", "error", err)
		return
	}
	_ = response.Body.Close()
}
