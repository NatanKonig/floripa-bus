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

// firstSightingLag é quanto esperar depois da partida programada: medido, o
// ônibus aparece no feed 97 s depois da partida na mediana (D14).
const firstSightingLag = time.Minute

// nextPollAt adia o sentido vazio até a próxima janela da tabela horária
// (expectedFrom zero = nenhuma janela), sem passar de safetyInterval, e o
// antecipa para logo depois da próxima partida (nextDeparture zero = nenhuma).
func nextPollAt(now time.Time, vehicleCount, emptyStreak int, expectedFrom, nextDeparture time.Time, settings config.Config) time.Time {
	backoff := now.Add(nextInterval(vehicleCount, emptyStreak, settings))
	if vehicleCount > 0 {
		return backoff
	}
	at := backoff
	if expectedFrom.IsZero() || expectedFrom.After(backoff) {
		at = now.Add(safetyInterval)
		if !expectedFrom.IsZero() && expectedFrom.Before(at) {
			at = expectedFrom
		}
	}
	if afterDeparture := nextDeparture.Add(firstSightingLag); !nextDeparture.IsZero() && afterDeparture.Before(at) {
		return afterDeparture
	}
	return at
}

// nextEmptyStreak recomeça o backoff quando uma partida programada passou
// desde a última consulta, para o sentido vazio ser vigiado de perto de novo.
func nextEmptyStreak(emptyStreak, vehicleCount int, departurePassed bool) int {
	switch {
	case vehicleCount > 0:
		return 0
	case departurePassed:
		return 1
	default:
		return emptyStreak + 1
	}
}
