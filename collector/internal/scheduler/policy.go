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
