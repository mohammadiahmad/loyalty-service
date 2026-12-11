package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"github.com/mohammadiahmad/loyalty-service/internal/db"
	earnfromride "github.com/mohammadiahmad/loyalty-service/internal/points/earn_from_ride"
)

func main() {
	eventPath := flag.String("event", "fixtures/ride_completed.json", "path to a RideCompleted JSON fixture")
	expirationDays := flag.Int("expiration-days", 0, "mock expiration duration in days; required for this local loader")
	flag.Parse()

	if *expirationDays <= 0 {
		log.Fatal("-expiration-days must be set to the policy duration you want to simulate")
	}
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL must be set")
	}

	event, err := readEvent(*eventPath)
	if err != nil {
		log.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := db.Open(ctx, databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	policy := func(_ context.Context, finishedAt time.Time) (time.Time, error) {
		return finishedAt.AddDate(0, 0, *expirationDays), nil
	}
	result, err := earnfromride.Handle(ctx, pool, event, policy)
	if err != nil {
		log.Fatal(err)
	}
	if result.AccountsCredited == 0 {
		fmt.Printf("event %s was already processed; no points added\n", event.EventID)
		return
	}
	fmt.Printf("event %s: credited %d points to %d account(s)\n", event.EventID, result.Points, result.AccountsCredited)
}

func readEvent(path string) (earnfromride.RideCompleted, error) {
	file, err := os.Open(path)
	if err != nil {
		return earnfromride.RideCompleted{}, fmt.Errorf("open event fixture: %w", err)
	}
	defer file.Close()

	var event earnfromride.RideCompleted
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&event); err != nil {
		return earnfromride.RideCompleted{}, fmt.Errorf("decode event fixture: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return earnfromride.RideCompleted{}, errors.New("event fixture must contain one JSON object")
		}
		return earnfromride.RideCompleted{}, fmt.Errorf("read event fixture: %w", err)
	}
	return event, nil
}
