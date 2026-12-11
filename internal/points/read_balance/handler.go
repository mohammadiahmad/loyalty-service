// Package readbalance provides the current spendable-points API slice.
package readbalance

import (
	"encoding/json"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type response struct {
	OwnerType       string      `json:"owner_type"`
	OwnerID         string      `json:"owner_id"`
	AvailablePoints json.Number `json:"available_points"`
}

// RegisterRoutes adds the current-balance endpoint to a Fiber router.
// The caller must enforce authentication and ownership before exposing this route.
func RegisterRoutes(router fiber.Router, pool *pgxpool.Pool) {
	router.Get("/points/:ownerType/:ownerID", func(c fiber.Ctx) error {
		ownerType := c.Params("ownerType")
		ownerID := strings.TrimSpace(c.Params("ownerID"))
		if ownerType != "passenger" && ownerType != "driver" {
			return fiber.NewError(fiber.StatusBadRequest, "ownerType must be passenger or driver")
		}
		if ownerID == "" {
			return fiber.NewError(fiber.StatusBadRequest, "ownerID is required")
		}

		var availablePoints string
		err := pool.QueryRow(c.Context(), `
			SELECT COALESCE(SUM(
				CASE
					WHEN entry.transaction_type = 'earn'
						THEN entry.points_delta - COALESCE(allocated.points, 0)
					ELSE entry.points_delta
				END
			), 0)::text
			FROM point_accounts AS account
			LEFT JOIN point_transactions AS entry
				ON entry.account_id = account.id
				AND (
					(entry.transaction_type = 'earn' AND entry.earned_at <= now() AND entry.expires_at > now())
					OR entry.transaction_type = 'adjustment'
				)
			LEFT JOIN LATERAL (
				SELECT SUM((lot->>'points')::numeric) AS points
				FROM point_transactions AS consuming
				CROSS JOIN LATERAL jsonb_array_elements(consuming.consumed_lots) AS lot
				WHERE consuming.account_id = entry.account_id
					AND consuming.transaction_type IN ('redeem', 'expire')
					AND lot->>'earning_transaction_id' = entry.id::text
			) AS allocated ON TRUE
			WHERE account.owner_type = $1 AND account.owner_id = $2
		`, ownerType, ownerID).Scan(&availablePoints)
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, "could not read points balance")
		}

		return c.JSON(response{
			OwnerType:       ownerType,
			OwnerID:         ownerID,
			AvailablePoints: json.Number(availablePoints),
		})
	})
}
