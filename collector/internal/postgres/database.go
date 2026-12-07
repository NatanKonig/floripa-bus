// Package postgres implementa o acesso a dados no Postgres (TimescaleDB + PostGIS).
package postgres

import (
	"context"
	"fmt"

	"github.com/pressly/goose/v3"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"github.com/NatanKonig/floripa-bus/collector/migrations"
)

func Open(databaseURL string) (*gorm.DB, error) {
	database, err := gorm.Open(gormpostgres.Open(databaseURL), &gorm.Config{
		NamingStrategy: schema.NamingStrategy{SingularTable: true},
		Logger:         logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("conectar ao banco: %w", err)
	}
	return database, nil
}

// Migrate aplica as migrações pendentes e devolve quantas foram aplicadas.
func Migrate(ctx context.Context, database *gorm.DB) (int, error) {
	connection, err := database.DB()
	if err != nil {
		return 0, err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, connection, migrations.Files)
	if err != nil {
		return 0, fmt.Errorf("carregar migrações: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return 0, fmt.Errorf("aplicar migrações: %w", err)
	}
	return len(results), nil
}
