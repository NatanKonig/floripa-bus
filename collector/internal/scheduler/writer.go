package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

const (
	saveTimeout    = 30 * time.Second
	bufferDuration = 30 * time.Minute
)

// writeObservations grava em lote a cada flushInterval. Se o banco falhar,
// o lote fica em memória e é tentado de novo no próximo ciclo, até o limite
// de ~30 min de coleta; acima disso as observações mais antigas são descartadas.
// Termina quando o canal de entrada é fechado, depois de uma última gravação.
func (collector *Collector) writeObservations() {
	ticker := time.NewTicker(collector.flushInterval)
	defer ticker.Stop()

	maxPending := int(collector.settings.RequestsPerSecond * bufferDuration.Seconds())
	var pending []observation
	for {
		select {
		case item, open := <-collector.observations:
			if !open {
				if remaining := collector.flush(pending, maxPending); len(remaining) > 0 {
					slog.Error("observações perdidas no desligamento: banco indisponível", "polls", len(remaining))
				}
				return
			}
			pending = append(pending, item)
		case <-ticker.C:
			pending = collector.flush(pending, maxPending)
		}
	}
}

func (collector *Collector) flush(pending []observation, maxPending int) []observation {
	if len(pending) == 0 {
		return pending
	}

	polls := make([]domain.Poll, 0, len(pending))
	var positions []domain.VehiclePosition
	for _, item := range pending {
		polls = append(polls, item.poll)
		positions = append(positions, item.positions...)
	}

	// Contexto próprio: a gravação final acontece depois do ctx da coleta ser cancelado.
	ctx, cancel := context.WithTimeout(context.Background(), saveTimeout)
	defer cancel()

	inserted, err := collector.observationStore.Save(ctx, polls, positions)
	if err != nil {
		slog.Error("falha ao gravar observações; nova tentativa no próximo ciclo",
			"pending_polls", len(pending), "error", err)
		if overflow := len(pending) - maxPending; overflow > 0 {
			slog.Error("buffer cheio: observações mais antigas descartadas", "dropped_polls", overflow)
			pending = pending[overflow:]
		}
		return pending
	}

	collector.stats.positionsInserted.Add(inserted)
	return pending[:0]
}
