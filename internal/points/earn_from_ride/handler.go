// Package earnfromride handles completed-ride events for the loyalty points slice.
package earnfromride

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const tomanPerPointAtTenPercent int64 = 10_000

// RideCompleted is the event contract consumed by this feature.
type RideCompleted struct {
	EventID         string    `json:"event_id"`
	RideID          string    `json:"ride_id"`
	FinishedAt      time.Time `json:"finished_at"`
	FareAmountToman int64     `json:"fare_amount_toman"`
	PassengerID     string    `json:"passenger_id"`
	DriverID        string    `json:"driver_id"`
}

// ExpirationPolicy resolves the expiry using the ride's finish time. A policy
// implementation can select different terms for rides finished at different times.
type ExpirationPolicy func(context.Context, time.Time) (time.Time, error)

// Result describes how many accounts received points. Reprocessing an event
// returns zero credited accounts because its idempotency keys already exist.
type Result struct {
	Points           int64
	AccountsCredited int
}

// Handle awards points to the passenger and driver in one database transaction.
func Handle(ctx context.Context, pool *pgxpool.Pool, event RideCompleted, expirationPolicy ExpirationPolicy) (Result, error) {
	if pool == nil {
		return Result{}, errors.New("database pool is required")
	}
	if expirationPolicy == nil {
		return Result{}, errors.New("expiration policy is required")
	}
	if err := validate(event); err != nil {
		return Result{}, err
	}

	points := pointsForFare(event.FareAmountToman)
	expiresAt, err := expirationPolicy(ctx, event.FinishedAt)
	if err != nil {
		return Result{}, fmt.Errorf("resolve point expiration: %w", err)
	}
	if !expiresAt.After(event.FinishedAt) {
		return Result{}, errors.New("point expiration must be after ride finish time")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("begin point award transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	result := Result{Points: points}
	participants := []struct {
		kind string
		id   string
	}{
		{kind: "passenger", id: event.PassengerID},
		{kind: "driver", id: event.DriverID},
	}

	for _, participant := range participants {
		var accountID pgtype.UUID
		err := tx.QueryRow(ctx, `
			INSERT INTO point_accounts (owner_type, owner_id)
			VALUES ($1, $2)
			ON CONFLICT (owner_type, owner_id)
			DO UPDATE SET owner_id = EXCLUDED.owner_id
			RETURNING id
		`, participant.kind, participant.id).Scan(&accountID)
		if err != nil {
			return Result{}, fmt.Errorf("get %s point account: %w", participant.kind, err)
		}

		tag, err := tx.Exec(ctx, `
			INSERT INTO point_transactions (
				account_id, transaction_type, points_delta, earned_at,
				expires_at, source_reference, idempotency_key
			)
			VALUES ($1, 'earn', $2, $3, $4, $5, $6)
			ON CONFLICT (account_id, idempotency_key) DO NOTHING
		`, accountID, points, event.FinishedAt, expiresAt, event.RideID, event.EventID)
		if err != nil {
			return Result{}, fmt.Errorf("record %s ride points: %w", participant.kind, err)
		}
		if tag.RowsAffected() == 1 {
			result.AccountsCredited++
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Result{}, fmt.Errorf("commit ride point award: %w", err)
	}

	return result, nil
}

func validate(event RideCompleted) error {
	if strings.TrimSpace(event.EventID) == "" {
		return errors.New("event_id is required")
	}
	if strings.TrimSpace(event.RideID) == "" {
		return errors.New("ride_id is required")
	}
	if strings.TrimSpace(event.PassengerID) == "" || strings.TrimSpace(event.DriverID) == "" {
		return errors.New("passenger_id and driver_id are required")
	}
	if event.FinishedAt.IsZero() {
		return errors.New("finished_at is required")
	}
	if event.FareAmountToman <= 0 {
		return errors.New("fare_amount_toman must be greater than zero")
	}
	return nil
}

// pointsForFare applies ceil(fare in Toman * 10% / 1000), exactly, without floats.
func pointsForFare(fareAmountToman int64) int64 {
	return 1 + (fareAmountToman-1)/tomanPerPointAtTenPercent
}
