package domain

import "time"

// TimeZone é o fuso dos horários da API, que vêm sem fuso.
const TimeZone = "America/Sao_Paulo"

// Um sentido tem ônibus esperado de windowLead antes da partida até windowTail
// depois da chegada programada; a folga final cobre viagens atrasadas.
const (
	windowLead = 15 * time.Minute
	windowTail = 30 * time.Minute
)

type routeDirection struct {
	routeID     int64
	directionID int16
}

// Schedule diz quando cada sentido deve ter ônibus na rua, pelo calendário
// vigente (docs/ARCHITECTURE.md §5.1). Feriados não entram: a API não os publica.
type Schedule struct {
	location      *time.Location
	services      map[int64]Service
	routeServices map[int64]map[int64]bool
	departures    map[routeDirection][]ScheduledDeparture
}

func NewSchedule(timetables []Timetable, location *time.Location) Schedule {
	schedule := Schedule{
		location:      location,
		services:      map[int64]Service{},
		routeServices: map[int64]map[int64]bool{},
		departures:    map[routeDirection][]ScheduledDeparture{},
	}
	for _, timetable := range timetables {
		for _, service := range timetable.Services {
			schedule.services[service.ID] = service
		}
		for _, departure := range timetable.Departures {
			if schedule.routeServices[departure.RouteID] == nil {
				schedule.routeServices[departure.RouteID] = map[int64]bool{}
			}
			schedule.routeServices[departure.RouteID][departure.ServiceID] = true
			key := routeDirection{departure.RouteID, departure.DirectionID}
			schedule.departures[key] = append(schedule.departures[key], departure)
		}
	}
	return schedule
}

// ExpectedFrom devolve a partir de quando o sentido deve ter ônibus: now se
// está dentro de uma janela, o início da próxima, ou zero se não há nenhuma.
// Olha também o dia de operação anterior, porque partidas como "24:30"
// pertencem a ele.
func (schedule Schedule) ExpectedFrom(direction Direction, now time.Time) time.Time {
	departures := schedule.departures[routeDirection{direction.RouteID, direction.DirectionID}]
	local := now.In(schedule.location)
	var next time.Time
	for dayOffset := -1; dayOffset <= 1; dayOffset++ {
		operatingDay := time.Date(local.Year(), local.Month(), local.Day()+dayOffset, 0, 0, 0, 0, schedule.location)
		effective := schedule.effectiveServices(direction.RouteID, operatingDay)
		for _, departure := range departures {
			if !effective[departure.ServiceID] {
				continue
			}
			start := operatingDay.Add(departure.Departure - windowLead)
			end := operatingDay.Add(departure.Arrival + windowTail)
			switch {
			case now.Before(start):
				if next.IsZero() || start.Before(next) {
					next = start
				}
			case now.Before(end):
				return now
			}
		}
	}
	return next
}

// effectiveServices aplica o calendário vigente: a API devolve também as
// versões antigas de cada tabela, então, por família, vale só a mais recente
// já em vigor que roda naquele dia da semana.
func (schedule Schedule) effectiveServices(routeID int64, operatingDay time.Time) map[int64]bool {
	date := time.Date(operatingDay.Year(), operatingDay.Month(), operatingDay.Day(), 0, 0, 0, 0, time.UTC)
	latestByFamily := map[string]Service{}
	for serviceID := range schedule.routeServices[routeID] {
		service := schedule.services[serviceID]
		if !service.Weekdays[operatingDay.Weekday()] || (service.ValidFrom != nil && service.ValidFrom.After(date)) {
			continue
		}
		family := ServiceFamily(service.Description)
		if current, found := latestByFamily[family]; found && !newer(service, current) {
			continue
		}
		latestByFamily[family] = service
	}

	effective := map[int64]bool{}
	for _, service := range latestByFamily {
		effective[service.ID] = true
	}
	return effective
}

func newer(candidate, current Service) bool {
	if candidate.ValidFrom == nil {
		return false
	}
	return current.ValidFrom == nil || candidate.ValidFrom.After(*current.ValidFrom)
}
