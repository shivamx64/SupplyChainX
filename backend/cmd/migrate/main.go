package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
)

func main() {
	down := flag.Bool("down", false, "roll back all migrations (maintenance only)")
	flag.Parse()

	dsn := os.Getenv("SCX_DATABASE_URL")
	if dsn == "" {
		slog.Error("SCX_DATABASE_URL is required")
		os.Exit(1)
	}

	if *down {
		if err := database.MigrateDown(dsn); err != nil {
			slog.Error("migration rollback failed", "error", err)
			os.Exit(1)
		}
		fmt.Println("all migrations rolled back")
		return
	}

	if err := database.Migrate(dsn); err != nil {
		slog.Error("migration failed", "error", err)
		os.Exit(1)
	}
	fmt.Println("migrations applied")
}
