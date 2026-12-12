// Package config lê a configuração do coletor a partir de variáveis de ambiente.
// Todo valor tem default que funciona localmente.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"
)

type Config struct {
	DatabaseURL       string
	MobilibusBaseURL  string
	ProjectID         int
	RequestsPerSecond float64
	Workers           int
	ActiveInterval    time.Duration
	IdleMin           time.Duration
	IdleMax           time.Duration
	CatalogRefresh    time.Duration
	HealthcheckURL    string
	APIAddress        string
	LogLevel          slog.Level
}

func Load() (Config, error) {
	var reader envReader

	config := Config{
		DatabaseURL:       reader.string("DATABASE_URL", "postgres://floripa:floripa@localhost:5432/floripa_bus?sslmode=disable"),
		MobilibusBaseURL:  reader.string("MOBILIBUS_BASE_URL", "https://mobilibus.com/api"),
		ProjectID:         reader.int("PROJECT_ID", 332),
		RequestsPerSecond: reader.float("REQUESTS_PER_SECOND", 4),
		Workers:           reader.int("WORKERS", 4),
		ActiveInterval:    reader.duration("ACTIVE_INTERVAL", 20*time.Second),
		IdleMin:           reader.duration("IDLE_MIN", 60*time.Second),
		IdleMax:           reader.duration("IDLE_MAX", 300*time.Second),
		CatalogRefresh:    reader.duration("CATALOG_REFRESH", 24*time.Hour),
		HealthcheckURL:    reader.string("HEALTHCHECK_URL", ""),
		APIAddress:        reader.string("API_ADDRESS", ":8080"),
		LogLevel:          reader.logLevel("LOG_LEVEL", slog.LevelInfo),
	}

	// Reporta todos os problemas de uma vez, em vez de um por boot.
	if err := errors.Join(append(reader.errors, config.validate()...)...); err != nil {
		return Config{}, fmt.Errorf("configuração inválida: %w", err)
	}
	return config, nil
}

func (config Config) validate() []error {
	var problems []error
	if config.ProjectID <= 0 {
		problems = append(problems, errors.New("PROJECT_ID deve ser positivo"))
	}
	if config.RequestsPerSecond <= 0 {
		problems = append(problems, errors.New("REQUESTS_PER_SECOND deve ser positivo"))
	}
	if config.Workers < 1 {
		problems = append(problems, errors.New("WORKERS deve ser pelo menos 1"))
	}
	if config.ActiveInterval <= 0 || config.IdleMin <= 0 || config.CatalogRefresh <= 0 {
		problems = append(problems, errors.New("ACTIVE_INTERVAL, IDLE_MIN e CATALOG_REFRESH devem ser positivos"))
	}
	if config.IdleMin > config.IdleMax {
		problems = append(problems, errors.New("IDLE_MIN não pode ser maior que IDLE_MAX"))
	}
	return problems
}

type envReader struct {
	errors []error
}

func (reader *envReader) string(key, fallback string) string {
	if value, found := os.LookupEnv(key); found {
		return value
	}
	return fallback
}

func (reader *envReader) int(key string, fallback int) int {
	return parseEnv(reader, key, fallback, strconv.Atoi)
}

func (reader *envReader) float(key string, fallback float64) float64 {
	return parseEnv(reader, key, fallback, func(raw string) (float64, error) {
		return strconv.ParseFloat(raw, 64)
	})
}

func (reader *envReader) duration(key string, fallback time.Duration) time.Duration {
	return parseEnv(reader, key, fallback, time.ParseDuration)
}

func (reader *envReader) logLevel(key string, fallback slog.Level) slog.Level {
	return parseEnv(reader, key, fallback, func(raw string) (slog.Level, error) {
		var level slog.Level
		err := level.UnmarshalText([]byte(raw))
		return level, err
	})
}

func parseEnv[T any](reader *envReader, key string, fallback T, parse func(string) (T, error)) T {
	raw, found := os.LookupEnv(key)
	if !found || raw == "" {
		return fallback
	}
	value, err := parse(raw)
	if err != nil {
		reader.errors = append(reader.errors, fmt.Errorf("%s=%q: %w", key, raw, err))
		return fallback
	}
	return value
}
