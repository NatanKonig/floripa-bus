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

// Stop é uma parada de ônibus, compartilhada por todos os sentidos que passam nela.
type Stop struct {
	ID        int64
	Name      string
	Latitude  float64
	Longitude float64
}

// ItineraryStop é uma parada na sequência de um sentido. ScheduledOffset é o
// tempo programado desde a partida até chegar nela.
type ItineraryStop struct {
	TripID          int64
	Sequence        int
	StopID          int64
	ScheduledOffset time.Duration
}

// Itinerary é o trajeto de um sentido: o desenho (encoded polyline, formato
// do Google Maps) e as paradas em ordem.
type Itinerary struct {
	TripID       int64
	EncodedShape string
	Stops        []Stop
	Sequence     []ItineraryStop
}

// Timetable é o catálogo de uma linha: seus sentidos e as partidas programadas.
type Timetable struct {
	Directions []Direction
	Services   []Service
	Departures []ScheduledDeparture
}

type Alert struct {
	ID          int64
	Cause       string
	Effect      string
	Title       string
	Description string
	RouteIDs    []int64
	ActiveFrom  time.Time
	ActiveTo    *time.Time
}
