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
// tripId identifica um sentido, não uma viagem individual.
type Direction struct {
	TripID      int64
	RouteID     int64
	DirectionID int16
	Headsign    string
}

// Service é uma versão da tabela horária de um sentido. Tabela nova vem com
// ID novo, então services são só inseridos, nunca atualizados (D8).
type Service struct {
	ID          int64
	TripID      int64
	Description string
	Weekdays    [7]bool // mesmo índice de time.Weekday: 0 = domingo
	ValidFrom   *time.Time
	Departures  []ScheduledDeparture
}

// ScheduledDeparture guarda horários como duração desde a meia-noite do dia
// de operação, porque a API entrega só "HH:MM".
type ScheduledDeparture struct {
	Departure            time.Duration
	Arrival              time.Duration
	WheelchairAccessible bool
}
