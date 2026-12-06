// Package domain contém os tipos centrais do sistema e regras puras sobre eles.
package domain

import "time"

type Route struct {
	ID        int64
	ShortName string
	LongName  string
	Color     string
}

// Direction é um sentido de uma linha. A API chama de "trip", mas cada
// tripId identifica um sentido (ou uma variante de trajeto dele), não uma
// viagem individual. Uma linha pode ter mais de um tripId no mesmo sentido.
type Direction struct {
	TripID      int64
	RouteID     int64
	DirectionID int16
	Headsign    string
}

// Service é um calendário do sistema inteiro (ex: "Dias Úteis -
// Convencional (23-11-2026)"), compartilhado por todas as linhas. Tabela
// horária nova vem com calendário novo, então services são só inseridos (D8).
type Service struct {
	ID          int64
	Description string
	Weekdays    [7]bool // mesmo índice de time.Weekday: 0 = domingo
	ValidFrom   *time.Time
}

// ScheduledDeparture é uma partida programada de um sentido num calendário.
// Pertence ao sentido e não ao tripId, porque a API publica as partidas por
// sentido. Horários são duração desde a meia-noite do dia de operação e
// podem passar de 24 h ("25:10").
type ScheduledDeparture struct {
	RouteID              int64
	DirectionID          int16
	ServiceID            int64
	Departure            time.Duration
	Arrival              time.Duration
	WheelchairAccessible bool
}

// Timetable é o catálogo de uma linha: seus sentidos e as partidas programadas.
type Timetable struct {
	Directions []Direction
	Services   []Service
	Departures []ScheduledDeparture
}
