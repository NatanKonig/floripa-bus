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
}

func LastDays(now time.Time, count int) []time.Time {
	days := make([]time.Time, count)
	for index := range days {
		days[index] = time.Date(now.Year(), now.Month(), now.Day()-(count-1-index), 0, 0, 0, 0, now.Location())
	}
	return days
}

func BuildHistory(metrics []HourlyMetric, days []time.Time, scheduled func(time.Time) ([24]int, *time.Time)) []DayHistory {
	history := make([]DayHistory, len(days))
	byDay := map[string]*DayHistory{}
	for index, day := range days {
		counts, since := scheduled(day)
		history[index] = DayHistory{Day: day.Format(time.DateOnly), Scheduled: counts}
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
