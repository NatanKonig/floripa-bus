package mobilibus

import (
	"context"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/NatanKonig/floripa-bus/collector/internal/domain"
)

const (
	titleIndex       = 1
	descriptionIndex = 2
)

type alertResponse struct {
	AlertID    int64  `json:"alertId"`
	ActiveFrom int64  `json:"activeFrom"`
	ActiveTo   *int64 `json:"activeTo"`
	Cause      string `json:"cause"`
	Effect     string `json:"effect"`
	Content    struct {
		Portuguese []string `json:"PT"`
	} `json:"content"`
	AffectedEntities struct {
		RouteIDs []int64 `json:"routeIds"`
	} `json:"affectedEntities"`
}

func (client *Client) Alerts(ctx context.Context) ([]domain.Alert, error) {
	var response []alertResponse
	if err := client.get(ctx, "alerts", url.Values{}, &response); err != nil {
		return nil, err
	}

	alerts := make([]domain.Alert, 0, len(response))
	for _, alert := range response {
		content := alert.Content.Portuguese
		if len(content) <= descriptionIndex {
			slog.Warn("alerta ignorado: conteúdo sem título e texto", "alert_id", alert.AlertID)
			continue
		}
		var activeTo *time.Time
		if alert.ActiveTo != nil {
			value := time.UnixMilli(*alert.ActiveTo)
			activeTo = &value
		}
		alerts = append(alerts, domain.Alert{
			ID:          alert.AlertID,
			Cause:       alert.Cause,
			Effect:      alert.Effect,
			Title:       strings.TrimSpace(content[titleIndex]),
			Description: strings.TrimSpace(content[descriptionIndex]),
			RouteIDs:    alert.AffectedEntities.RouteIDs,
			ActiveFrom:  time.UnixMilli(alert.ActiveFrom),
			ActiveTo:    activeTo,
		})
	}
	return alerts, nil
}
