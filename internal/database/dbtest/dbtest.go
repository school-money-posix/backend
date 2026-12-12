package dbtest

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"school-money-posix/backend/internal/database"
	"school-money-posix/backend/internal/database/ledger"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const image = "postgres:18"

var db *gorm.DB

func Main(m *testing.M) {
	flag.Parse()
	if testing.Short() {
		os.Exit(m.Run())
	}

	ctr, err := start(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "dbtest: %v\n", err)
		if ctr != nil {
			_ = testcontainers.TerminateContainer(ctr)
		}
		os.Exit(1)
	}

	code := m.Run()

	if err := testcontainers.TerminateContainer(ctr); err != nil {
		fmt.Fprintf(os.Stderr, "dbtest: terminate postgres: %v\n", err)
	}
	os.Exit(code)
}

func DB(t *testing.T) *gorm.DB {
	t.Helper()
	if testing.Short() {
		t.Skip("needs Docker; skipped in -short mode")
	}
	if db == nil {
		t.Fatal("dbtest: call dbtest.Main(m) from TestMain")
	}
	if err := reset(t.Context()); err != nil {
		t.Fatalf("dbtest: reset: %v", err)
	}
	return db
}

func start(ctx context.Context) (*tcpostgres.PostgresContainer, error) {
	ctr, err := tcpostgres.Run(ctx, image,
		tcpostgres.WithDatabase("test"),
		tcpostgres.WithUsername("test"),
		tcpostgres.WithPassword("test"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		return ctr, fmt.Errorf("start postgres: %w", err)
	}

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return ctr, fmt.Errorf("connection string: %w", err)
	}

	db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{
		TranslateError: true,
		Logger:         logger.Discard,
	})
	if err != nil {
		return ctr, fmt.Errorf("open postgres: %w", err)
	}

	if err := database.Migrate(db); err != nil {
		return ctr, fmt.Errorf("migrate: %w", err)
	}
	return ctr, nil
}

func reset(ctx context.Context) error {
	var tables []string
	if err := db.WithContext(ctx).Raw("SELECT tablename FROM pg_tables WHERE schemaname = 'public'").Scan(&tables).Error; err != nil {
		return fmt.Errorf("list tables: %w", err)
	}
	if err := db.WithContext(ctx).Exec("TRUNCATE " + strings.Join(tables, ", ") + " RESTART IDENTITY CASCADE").Error; err != nil {
		return fmt.Errorf("truncate: %w", err)
	}
	if _, err := ledger.New(db).EnsureExternalAccount(ctx); err != nil {
		return fmt.Errorf("ensure external account: %w", err)
	}
	return nil
}
