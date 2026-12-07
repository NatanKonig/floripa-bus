package postgres

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type route struct {
	RouteID   int64 `gorm:"primaryKey"`
	ShortName string
	LongName  string
	Color     string
	UpdatedAt time.Time
}

type routeDirection struct {
	TripID      int64 `gorm:"primaryKey"`
	RouteID     int64
	DirectionID int16
	Headsign    string
	UpdatedAt   time.Time
}

type service struct {
	ServiceID   int64 `gorm:"primaryKey"`
	Description string
	Weekdays    array[bool]
	ValidFrom   *time.Time
}

type scheduledDeparture struct {
	RouteID              int64    `gorm:"primaryKey"`
	DirectionID          int16    `gorm:"primaryKey"`
	ServiceID            int64    `gorm:"primaryKey"`
	DepartureTime        interval `gorm:"primaryKey"`
	ArrivalTime          interval
	WheelchairAccessible bool
}

type stop struct {
	StopID    int64 `gorm:"primaryKey"`
	Name      string
	Location  point
	UpdatedAt time.Time
}

type routeDirectionStop struct {
	TripID          int64 `gorm:"primaryKey"`
	StopSequence    int   `gorm:"primaryKey"`
	StopID          int64 `gorm:"primaryKey"`
	ScheduledOffset interval
}

type alert struct {
	AlertID     int64 `gorm:"primaryKey"`
	Cause       string
	Effect      string
	Title       string
	Description string
	RouteIDs    array[int64]
	ActiveFrom  time.Time
	ActiveTo    *time.Time
}

type poll struct {
	PolledAt     time.Time
	TripID       int64
	HTTPStatus   int
	VehicleCount int
	LatencyMs    int64
}

type vehiclePosition struct {
	PositionAt       time.Time
	VehicleID        string
	FetchedAt        time.Time
	TripID           int64
	RouteID          int64
	Location         point
	Heading          int
	DelaySeconds     int
	PercentTravelled int
	ScheduledStart   interval
	StopSequence     int
}

// Tipos do Postgres que o GORM não conhece: cada um diz como virar valor SQL.

type interval time.Duration

func (value interval) Value() (driver.Value, error) {
	return fmt.Sprintf("%d microseconds", time.Duration(value).Microseconds()), nil
}

type array[T bool | int64] []T

func (value array[T]) Value() (driver.Value, error) {
	items := make([]string, len(value))
	for index, item := range value {
		items[index] = fmt.Sprint(item)
	}
	return "{" + strings.Join(items, ",") + "}", nil
}

type point struct {
	Latitude  float64
	Longitude float64
}

func (value point) GormValue(context.Context, *gorm.DB) clause.Expr {
	return gorm.Expr("ST_SetSRID(ST_MakePoint(?, ?), 4326)::geography", value.Longitude, value.Latitude)
}

func (*point) Scan(any) error {
	return errors.New("leitura de geography não suportada")
}

// Value só existe para o GORM aceitar o tipo; a escrita real usa GormValue.
func (point) Value() (driver.Value, error) {
	return nil, errors.New("use GormValue")
}

type encodedLineString string

func (value encodedLineString) GormValue(context.Context, *gorm.DB) clause.Expr {
	return gorm.Expr("ST_LineFromEncodedPolyline(?)::geography", string(value))
}
