// Package mockrideevent exposes a local-only adapter for creating sample ride records.
package mockrideevent

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
	earnfromride "github.com/mohammadiahmad/loyalty-service/internal/points/earn_from_ride"
)

type request struct {
	Event          earnfromride.RideCompleted `json:"event"`
	ExpirationDays int                        `json:"expiration_days"`
}

// RegisterRoutes adds the development-only mock ride event endpoint.
func RegisterRoutes(router fiber.Router, pool *pgxpool.Pool) {
	router.Post("/ride-completed", func(c fiber.Ctx) error {
		var body request
		if err := json.Unmarshal(c.Body(), &body); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, "invalid JSON request body")
		}
		if body.ExpirationDays <= 0 {
			return fiber.NewError(fiber.StatusBadRequest, "expiration_days must be greater than zero")
		}
		if strings.TrimSpace(body.Event.EventID) == "" ||
			strings.TrimSpace(body.Event.RideID) == "" ||
			strings.TrimSpace(body.Event.PassengerID) == "" ||
			strings.TrimSpace(body.Event.DriverID) == "" ||
			body.Event.FareAmountToman <= 0 || body.Event.FinishedAt.IsZero() {
			return fiber.NewError(fiber.StatusBadRequest, "event requires IDs, a positive fare, and finished_at")
		}

		policy := func(_ context.Context, finishedAt time.Time) (time.Time, error) {
			return finishedAt.AddDate(0, 0, body.ExpirationDays), nil
		}
		result, err := earnfromride.Handle(c.Context(), pool, body.Event, policy)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, "could not process the mock ride event")
		}
		return c.JSON(fiber.Map{
			"event_id":           body.Event.EventID,
			"points_per_account": result.Points,
			"accounts_credited":  result.AccountsCredited,
			"already_processed":  result.AccountsCredited == 0,
		})
	})
}
