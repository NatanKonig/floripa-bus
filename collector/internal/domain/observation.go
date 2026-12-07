package domain

import (
	"fmt"
	"time"
)

// Poll registra toda consulta à API, inclusive vazias e com erro: é a prova
// de que estávamos coletando naquele momento (D5).
type Poll struct {
	PolledAt     time.Time
	TripID       int64
	HTTPStatus   int // 0 quando não houve resposta (timeout, falha de rede)
	VehicleCount int
	Latency      time.Duration
}

// ResponseError é devolvido quando a API respondeu, mas a resposta não serve:
// status diferente de 200 ou corpo que não é o JSON esperado. Separa "a API
// respondeu mal" de "não houve resposta" no registro das consultas.
type ResponseError struct {
	Path       string
	StatusCode int
	Reason     string
}

func (responseError *ResponseError) Error() string {
	return fmt.Sprintf("GET %s: status %d: %s", responseError.Path, responseError.StatusCode, responseError.Reason)
}

type VehiclePosition struct {
	VehicleID        string
	PositionAt       time.Time
	FetchedAt        time.Time
	TripID           int64
	RouteID          int64
	Latitude         float64
	Longitude        float64
	Heading          int
	DelaySeconds     int // negativo = adiantado
	PercentTravelled int
	ScheduledStart   time.Duration
	StopSequence     int // próxima parada, na mesma numeração de route_direction_stop
}
