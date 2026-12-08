package domain

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ParseClock converte "HH:MM" ou "HH:MM:SS" em duração desde a meia-noite.
// Aceita horas >= 24: em transporte, "24:10" é 00:10 do dia seguinte, ainda
// no mesmo dia de operação.
func ParseClock(clock string) (time.Duration, error) {
	parts := strings.Split(clock, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, fmt.Errorf("horário %q: formato esperado HH:MM ou HH:MM:SS", clock)
	}

	units := []time.Duration{time.Hour, time.Minute, time.Second}
	var total time.Duration
	for index, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 || (index > 0 && number > 59) {
			return 0, fmt.Errorf("horário %q: campo %q inválido", clock, part)
		}
		total += time.Duration(number) * units[index]
	}
	return total, nil
}

// PositionAt monta o instante de um ponto de GPS. A API manda só a hora
// ("17:45:17"); a data vem de quando o ponto foi buscado. Na virada da
// meia-noite isso erra por um dia, então uma diferença maior que 12 h move o
// ponto para o dia anterior ou seguinte.
func PositionAt(fetchedAt time.Time, clock time.Duration, location *time.Location) time.Time {
	fetchedLocal := fetchedAt.In(location)
	hours := int(clock / time.Hour)
	minutes := int(clock % time.Hour / time.Minute)
	seconds := int(clock % time.Minute / time.Second)
	position := time.Date(fetchedLocal.Year(), fetchedLocal.Month(), fetchedLocal.Day(), hours, minutes, seconds, 0, location)

	switch difference := position.Sub(fetchedAt); {
	case difference > 12*time.Hour:
		return position.AddDate(0, 0, -1)
	case difference < -12*time.Hour:
		return position.AddDate(0, 0, 1)
	default:
		return position
	}
}

var validFromPattern = regexp.MustCompile(`\((\d{2})-(\d{2})-(\d{4})\)`)

// ParseValidFrom extrai a data de vigência da descrição de uma tabela
// horária, ex: "Dias Úteis - Convencional (23-11-2026)". Nil se não houver.
func ParseValidFrom(description string) *time.Time {
	match := validFromPattern.FindStringSubmatch(description)
	if match == nil {
		return nil
	}
	date, err := time.Parse("02-01-2006", match[1]+"-"+match[2]+"-"+match[3])
	if err != nil {
		return nil
	}
	return &date
}

// ServiceFamily é a descrição de uma tabela horária sem a data de vigência:
// as versões de uma mesma tabela têm a mesma família.
func ServiceFamily(description string) string {
	return strings.TrimSpace(validFromPattern.ReplaceAllString(description, ""))
}
