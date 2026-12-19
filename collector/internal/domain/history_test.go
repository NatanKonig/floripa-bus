package domain

import (
	"testing"
	"time"
)

func TestLastDays(t *testing.T) {
	location, err := time.LoadLocation(TimeZone)
	if err != nil {
		t.Fatal(err)
	}

	testCases := []struct {
		name  string
		now   time.Time
		count int
		want  []string
	}{
		{"vira o mês, logo depois da meia-noite", time.Date(2026, 12, 1, 0, 30, 0, 0, location), 3, []string{"2026-11-29", "2026-11-30", "2026-12-01"}},
		{"só hoje", time.Date(2026, 12, 12, 23, 59, 0, 0, location), 1, []string{"2026-12-12"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := LastDays(testCase.now, testCase.count)
			if len(got) != len(testCase.want) {
				t.Fatalf("LastDays() = %d dias, esperado %d", len(got), len(testCase.want))
			}
			for index, day := range got {
				if day.Format(time.DateOnly) != testCase.want[index] || day.Hour() != 0 || day.Location() != location {
					t.Errorf("LastDays()[%d] = %v, esperado meia-noite local de %s", index, day, testCase.want[index])
				}
			}
		})
	}
}

func TestBuildHistory(t *testing.T) {
	days := LastDays(time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC), 2)
	metrics := []HourlyMetric{
		{Day: "2026-12-12", Hour: 8, Metric: "buses", Value: 5},
		{Day: "2026-12-12", Hour: 8, Metric: "seen", Value: 7},
		{Day: "2026-12-11", Hour: 9, Metric: "headway", Value: 12.5},
		{Day: "2026-12-11", Hour: 9, Metric: "trip", Value: 48},
		{Day: "2026-12-01", Hour: 9, Metric: "buses", Value: 99},
	}
	since := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	scheduled := func(day time.Time) ([24]int, *time.Time) {
		var counts [24]int
		counts[day.Day()%24] = 1
		return counts, &since
	}

	collectedHours := map[string]int{"2026-12-11": 24, "2026-12-12": 15}

	got := BuildHistory(metrics, days, collectedHours, scheduled)

	if len(got) != 2 || got[0].Day != "2026-12-11" || got[1].Day != "2026-12-12" {
		t.Fatalf("dias = %+v, esperado 11 e 12/12 em ordem", got)
	}
	if got[1].Buses[8] != 5 || got[1].Seen[8] != 7 || got[1].Scheduled[12] != 1 {
		t.Errorf("12/12 = ônibus %d, vistas %d, programadas %v; esperado 5, 7 e 1 às 12h", got[1].Buses[8], got[1].Seen[8], got[1].Scheduled)
	}
	if got[0].Headway[9] == nil || *got[0].Headway[9] != 12.5 || got[0].Trip[9] == nil || *got[0].Trip[9] != 48 {
		t.Errorf("11/12 às 9h = intervalo %v, viagem %v; esperado 12,5 e 48", got[0].Headway[9], got[0].Trip[9])
	}
	if !got[0].Complete || got[1].Complete {
		t.Errorf("Complete = %v e %v, esperado 11/12 completo (24 h) e 12/12 não (15 h)", got[0].Complete, got[1].Complete)
	}
	if got[1].TimetableSince != "2026-01-10" {
		t.Errorf("TimetableSince = %q, esperado 2026-01-10", got[1].TimetableSince)
	}
	if got[0].Headway[8] != nil {
		t.Errorf("hora sem medida = %v, esperado nula", *got[0].Headway[8])
	}
	for _, day := range got {
		if day.Buses[9] == 99 {
			t.Errorf("métrica de 01/12, fora do período, entrou em %s", day.Day)
		}
	}
}
