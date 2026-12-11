package scheduler

import (
	"time"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

type directionState struct {
	direction    domain.Direction
	nextPollAt   time.Time
	lastPolledAt time.Time
	emptyStreak  int
	// nextDeparture é a próxima partida programada vista na última consulta vazia.
	nextDeparture time.Time
}

// directionQueue é uma fila de prioridade (via container/heap) que entrega
// sempre o sentido com a próxima consulta mais antiga.
type directionQueue []*directionState

func (queue directionQueue) Len() int { return len(queue) }

func (queue directionQueue) Less(left, right int) bool {
	return queue[left].nextPollAt.Before(queue[right].nextPollAt)
}

func (queue directionQueue) Swap(left, right int) {
	queue[left], queue[right] = queue[right], queue[left]
}

func (queue *directionQueue) Push(item any) {
	*queue = append(*queue, item.(*directionState))
}

func (queue *directionQueue) Pop() any {
	previous := *queue
	last := previous[len(previous)-1]
	previous[len(previous)-1] = nil
	*queue = previous[:len(previous)-1]
	return last
}

func (queue directionQueue) peek() *directionState {
	if len(queue) == 0 {
		return nil
	}
	return queue[0]
}
