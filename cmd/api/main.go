// Command api runs the Job Recurring HTTP server.
package main

import (
	"log"
	"os"
	_ "time/tzdata" // IANA zone names must load on hosts without a zone database

	"github.com/joho/godotenv"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"recurringjob/internal/app"
	"recurringjob/internal/common/auth"
	"recurringjob/internal/common/dbconfig"
)

func main() {
	_ = godotenv.Load() // optional .env; real environment variables win

	keys, err := auth.ParseKeys(os.Getenv("API_KEYS"))
	if err != nil {
		log.Fatal(err)
	}

	db, err := gorm.Open(postgres.Open(dbconfig.DatabaseURL()), &gorm.Config{})
	if err != nil {
		log.Fatalf("connect to database: %v", err)
	}

	r := app.NewServer(db, keys)

	addr := ":" + dbconfig.Env("PORT", "8080")
	log.Printf("listening on %s", addr)
	if err := r.Run(addr); err != nil {
		log.Fatal(err)
	}
}
