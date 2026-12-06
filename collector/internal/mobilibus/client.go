// Package mobilibus é o cliente da API pública da Mobilibus usada pelo app
// Floripa no Ponto. Converte as respostas da API para os tipos do domain.
package mobilibus

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	userAgent      = "floripa-bus-research/0.1"
	requestTimeout = 20 * time.Second
)

// StatusError é devolvido quando a API responde com status diferente de 200.
type StatusError struct {
	Path       string
	StatusCode int
	Body       string
}

func (statusError *StatusError) Error() string {
	return fmt.Sprintf("GET %s: status %d: %s", statusError.Path, statusError.StatusCode, statusError.Body)
}

type Client struct {
	baseURL    string
	projectID  int
	location   *time.Location
	httpClient *http.Client
}

func NewClient(baseURL string, projectID int) (*Client, error) {
	// A API devolve horários locais sem fuso.
	location, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return nil, fmt.Errorf("carregar fuso horário: %w", err)
	}
	return &Client{
		baseURL:    baseURL,
		projectID:  projectID,
		location:   location,
		httpClient: &http.Client{Timeout: requestTimeout},
	}, nil
}

func (client *Client) get(ctx context.Context, path string, parameters url.Values, target any) error {
	parameters.Set("project_id", strconv.Itoa(client.projectID))
	address := client.baseURL + "/" + path + "?" + parameters.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return fmt.Errorf("montar requisição %s: %w", path, err)
	}
	request.Header.Set("User-Agent", userAgent)

	response, err := client.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		return &StatusError{Path: path, StatusCode: response.StatusCode, Body: string(body)}
	}
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		return fmt.Errorf("decodificar resposta de %s: %w", path, err)
	}
	return nil
}
