package domain

import (
	"testing"
	"time"
)

// testSchedule tem uma versão antiga, uma vigente e uma futura dos dias
// úteis, mais a tabela de sábado.
func testSchedule(t *testing.T) (Schedule, *time.Location) {
	t.Helper()
	location, err := time.LoadLocation(TimeZone)
	if err != nil {
		t.Fatal(err)
	}
	weekdays := [7]bool{false, true, true, true, true, true, false}
	saturdays := [7]bool{false, false, false, false, false, false, true}
	timetable := Timetable{
		Services: []Service{
			service(100, "Dias Úteis - Convencional (18-08-2026)", weekdays),
			service(101, "Dias Úteis - Convencional (23-11-2026)", weekdays),
			service(102, "Dias Úteis - Convencional (14-12-2026)", weekdays),
			service(200, "Sábados - Convencional (23-11-2026)", saturdays),
		},
		Departures: []ScheduledDeparture{
			departure(100, "06:00", "07:00"),
			departure(101, "08:00", "09:00"),
			departure(101, "23:50", "24:40"),
			departure(102, "05:00", "06:00"),
			departure(200, "10:00", "11:00"),
		},
	}
	return NewSchedule([]Timetable{timetable}, location), location
}

func TestScheduleExpectedFrom(t *testing.T) {
	schedule, location := testSchedule(t)
	direction := Direction{TripID: 1, RouteID: 1, DirectionID: 0}

	testCases := []struct {
		name string
		now  string
		want string
	}{
		{"antes da janela; versão antiga e futura ignoradas", "2026-12-07 05:00:00", "2026-12-07 07:45:00"},
		{"dentro da janela", "2026-12-07 08:30:00", "2026-12-07 08:30:00"},
		{"depois da janela, espera a última do dia", "2026-12-07 09:40:00", "2026-12-07 23:35:00"},
		{"viagem do dia anterior que passa da meia-noite", "2026-12-08 00:20:00", "2026-12-08 00:20:00"},
		{"sábado usa só a tabela de sábado", "2026-12-12 09:00:00", "2026-12-12 09:45:00"},
		{"versão nova entra em vigor no dia seguinte", "2026-12-13 12:00:00", "2026-12-14 04:45:00"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			now := mustParseLocalTime(t, testCase.now, location)
			want := mustParseLocalTime(t, testCase.want, location)
			if got := schedule.ExpectedFrom(direction, now); !got.Equal(want) {
				t.Errorf("ExpectedFrom(%s) = %v, esperado %v", testCase.now, got, want)
			}
		})
	}

	withoutDepartures := Direction{TripID: 2, RouteID: 1, DirectionID: 1}
	if got := schedule.ExpectedFrom(withoutDepartures, time.Now()); !got.IsZero() {
		t.Errorf("ExpectedFrom(sentido sem partidas) = %v, esperado zero", got)
	}
}

func TestScheduleNextDeparture(t *testing.T) {
	schedule, location := testSchedule(t)
	direction := Direction{TripID: 1, RouteID: 1, DirectionID: 0}

	testCases := []struct {
		name string
		now  string
		want string
	}{
		{"antes da primeira; versão antiga e futura ignoradas", "2026-12-07 05:00:00", "2026-12-07 08:00:00"},
		{"na hora da partida, espera a seguinte", "2026-12-07 08:00:00", "2026-12-07 23:50:00"},
		{"depois da última do dia, vai para o dia seguinte", "2026-12-07 23:55:00", "2026-12-08 08:00:00"},
		{"sábado usa só a tabela de sábado", "2026-12-12 09:00:00", "2026-12-12 10:00:00"},
		{"versão nova entra em vigor no dia seguinte", "2026-12-13 12:00:00", "2026-12-14 05:00:00"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			now := mustParseLocalTime(t, testCase.now, location)
			want := mustParseLocalTime(t, testCase.want, location)
			if got := schedule.NextDeparture(direction, now); !got.Equal(want) {
				t.Errorf("NextDeparture(%s) = %v, esperado %v", testCase.now, got, want)
			}
		})
	}

	withoutDepartures := Direction{TripID: 2, RouteID: 1, DirectionID: 1}
	if got := schedule.NextDeparture(withoutDepartures, time.Now()); !got.IsZero() {
		t.Errorf("NextDeparture(sentido sem partidas) = %v, esperado zero", got)
	}
}

func service(id int64, description string, weekdays [7]bool) Service {
	return Service{ID: id, Description: description, Weekdays: weekdays, ValidFrom: ParseValidFrom(description)}
}

func departure(serviceID int64, departureClock, arrivalClock string) ScheduledDeparture {
	departureTime, _ := ParseClock(departureClock)
	arrivalTime, _ := ParseClock(arrivalClock)
	return ScheduledDeparture{RouteID: 1, DirectionID: 0, ServiceID: serviceID, Departure: departureTime, Arrival: arrivalTime}
}

func TestScheduleDeparturesByHour(t *testing.T) {
	schedule, location := testSchedule(t)
	lateNight := NewSchedule([]Timetable{{
		Services:   []Service{service(300, "Dias Úteis - Convencional (23-11-2026)", [7]bool{false, true, true, true, true, true, false})},
		Departures: []ScheduledDeparture{departure(300, "25:10", "26:00")},
	}}, location)

	testCases := []struct {
		name     string
		schedule Schedule
		routeID  int64
		day      string
		want     map[int]int
	}{
		{"dia útil: só a versão vigente", schedule, 1, "2026-12-07 12:00:00", map[int]int{8: 1, 23: 1}},
		{"sábado: só a tabela de sábado", schedule, 1, "2026-12-12 12:00:00", map[int]int{10: 1}},
		{"linha sem tabela", schedule, 99, "2026-12-07 12:00:00", map[int]int{}},
		{"25:10 de segunda conta à 1h de terça", lateNight, 1, "2026-12-08 12:00:00", map[int]int{1: 1}},
		{"25:10 não conta na própria segunda", lateNight, 1, "2026-12-07 12:00:00", map[int]int{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := testCase.schedule.DeparturesByHour(testCase.routeID, mustParseLocalTime(t, testCase.day, location))
			var want [24]int
			for hour, count := range testCase.want {
				want[hour] = count
			}
			if got != want {
				t.Errorf("DeparturesByHour(%s) = %v, esperado %v", testCase.day, got, want)
			}
		})
	}
}

func TestScheduleTimetableSince(t *testing.T) {
	schedule, location := testSchedule(t)
	testCases := []struct {
		name string
		day  string
		want string
	}{
		{"dia útil usa a versão vigente, não a futura", "2026-12-07 12:00:00", "2026-11-23"},
		{"domingo sem tabela", "2026-12-13 12:00:00", ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := ""
			if since := schedule.TimetableSince(1, mustParseLocalTime(t, testCase.day, location)); since != nil {
				got = since.Format(time.DateOnly)
			}
			if got != testCase.want {
				t.Errorf("TimetableSince(%s) = %q, esperado %q", testCase.day, got, testCase.want)
			}
		})
	}
}
