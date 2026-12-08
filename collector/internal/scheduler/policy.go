package scheduler

import (
	"time"

	"github.com/NatanKonig/floripa-bus/collector/internal/config"
)

// nextInterval define quando um sentido volta a ser consultado: com ônibus
// rodando, logo; vazio (ou com erro), o intervalo dobra a cada vez até o teto.
func nextInterval(vehicleCount, emptyStreak int, settings config.Config) time.Duration {
	if vehicleCount > 0 {
		return settings.ActiveInterval
	}
	interval := settings.IdleMin
	for range emptyStreak - 1 {
		interval *= 2
		if interval >= settings.IdleMax {
			return settings.IdleMax
		}
	}
	return min(interval, settings.IdleMax)
}

// safetyInterval é a consulta mínima de um sentido vazio fora da tabela
// horária, para não perder viagem extra, de feriado ou fora do programado.
const safetyInterval = 30 * time.Minute

// nextPollAt adia o sentido vazio até a próxima janela da tabela horária
// (expectedFrom zero = nenhuma janela), sem passar de safetyInterval.
func nextPollAt(now time.Time, vehicleCount, emptyStreak int, expectedFrom time.Time, settings config.Config) time.Time {
	backoff := now.Add(nextInterval(vehicleCount, emptyStreak, settings))
	if vehicleCount > 0 || (!expectedFrom.IsZero() && !expectedFrom.After(backoff)) {
		return backoff
	}
	safety := now.Add(safetyInterval)
	if expectedFrom.IsZero() || expectedFrom.After(safety) {
		return safety
	}
	return expectedFrom
}
