package database

import (
	"awesomeProject02/internal/infra/config"
	"fmt"

	"github.com/bytedance/gopkg/util/logger"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

func Init(cfg *config.DatabaseConfig, log *zap.Logger) error {
	var err error
	var dialector gorm.Dialector
	switch cfg.Driver {
	case "postgres":
		dsn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
			cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.DBName, cfg.SSLMode)
		dialector = postgres.Open(dsn)
	default:
		return fmt.Errorf("unsupported driver: %s", cfg.Driver)
	}

	gormLogger := logger.New(
		log.Sugar(),
		logger.Config{
			LogLevel:                  logger.Info,
			IgnoreRecordNotFoundError: true,
		},
	)

	DB, err = gorm.Open(dialector, &gorm.Config{
		Logger: gormLogger,
	})
	return err
}

func AutoMigrate(models ...any) error {
	return DB.AutoMigrate(models...)
}
