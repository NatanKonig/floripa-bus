package domain

import "time"

type HourlyMetric struct {
	Day    string
	Hour   int
	Metric string
	Value  float64
}

// Índice dos vetores = hora local; nulo = sem medida naquela hora.
type DayHistory struct {
	Day       string       `json:"day"`
	Buses     [24]int      `json:"buses"`
	Seen      [24]int      `json:"seen"`
	Scheduled [24]int      `json:"scheduled"`
	Headway   [24]*float64 `json:"headwayMinutes"`
	Trip      [24]*float64 `json:"tripMinutes"`
	// Início da tabela horária usada nas programadas, AAAA-MM-DD.
	TimetableSince string `json:"timetableSince,omitempty"`
	// Coleta com consulta bem-sucedida em todas as 24 horas: só esses dias
	// entram na comparação.
	Complete bool `json:"complete"`
}

func LastDays(now time.Time, count int) []time.Time {
	days := make([]time.Time, count)
	for index := range days {
		days[index] = time.Date(now.Year(), now.Month(), now.Day()-(count-1-index), 0, 0, 0, 0, now.Location())
	}
	return days
}

// collectedHours: horas locais com consulta bem-sucedida, por dia AAAA-MM-DD.
func BuildHistory(metrics []HourlyMetric, days []time.Time, collectedHours map[string]int, scheduled func(time.Time) ([24]int, *time.Time)) []DayHistory {
	history := make([]DayHistory, len(days))
	byDay := map[string]*DayHistory{}
	for index, day := range days {
		counts, since := scheduled(day)
		key := day.Format(time.DateOnly)
		history[index] = DayHistory{Day: key, Scheduled: counts, Complete: collectedHours[key] == 24}
		if since != nil {
			history[index].TimetableSince = since.Format(time.DateOnly)
		}
		byDay[history[index].Day] = &history[index]
	}
	for _, metric := range metrics {
		day, found := byDay[metric.Day]
		if !found || metric.Hour < 0 || metric.Hour > 23 {
			continue
		}
		value := metric.Value
		switch metric.Metric {
		case "buses":
			day.Buses[metric.Hour] = int(value)
		case "seen":
			day.Seen[metric.Hour] = int(value)
		case "headway":
			day.Headway[metric.Hour] = &value
		case "trip":
			day.Trip[metric.Hour] = &value
		}
	}
	return history
}
