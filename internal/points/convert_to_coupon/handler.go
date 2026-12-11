// Package converttocoupon converts spendable points into locally issued coupons.
package converttocoupon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const tomanPerPoint int64 = 5

var (
	ErrAccountNotFound     = errors.New("point account not found")
	ErrInsufficientPoints  = errors.New("not enough available points")
	ErrIdempotencyConflict = errors.New("idempotency key was already used for a different conversion")
	ErrInvalidRequest      = errors.New("invalid conversion request")
)

type Request struct {
	OwnerType      string `json:"owner_type"`
	OwnerID        string `json:"owner_id"`
	Points         int64  `json:"points"`
	IdempotencyKey string `json:"idempotency_key"`
}

type Coupon struct {
	ID         string `json:"coupon_id"`
	Code       string `json:"coupon_code"`
	Points     int64  `json:"points_spent"`
	ValueToman int64  `json:"value_toman"`
}

type response struct {
	Coupon
	AlreadyIssued bool `json:"already_issued"`
}

type earningLot struct {
	id        pgtype.UUID
	remaining int64
}

type consumedLot struct {
	EarningTransactionID string `json:"earning_transaction_id"`
	Points               int64  `json:"points"`
}

// Convert spends the requested points and issues a coupon atomically.
// Points are consumed from the lots that expire soonest.
func Convert(ctx context.Context, pool *pgxpool.Pool, request Request) (Coupon, bool, error) {
	request.OwnerType = strings.TrimSpace(request.OwnerType)
	request.OwnerID = strings.TrimSpace(request.OwnerID)
	request.IdempotencyKey = strings.TrimSpace(request.IdempotencyKey)
	if (request.OwnerType != "passenger" && request.OwnerType != "driver") ||
		request.OwnerID == "" || request.Points <= 0 || request.IdempotencyKey == "" ||
		request.Points > math.MaxInt64/tomanPerPoint {
		return Coupon{}, false, ErrInvalidRequest
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return Coupon{}, false, fmt.Errorf("begin coupon conversion: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var accountID pgtype.UUID
	err = tx.QueryRow(ctx, `
		SELECT id
		FROM point_accounts
		WHERE owner_type = $1 AND owner_id = $2
		FOR UPDATE
	`, request.OwnerType, request.OwnerID).Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Coupon{}, false, ErrAccountNotFound
	}
	if err != nil {
		return Coupon{}, false, fmt.Errorf("lock point account: %w", err)
	}

	previous, err := findIdempotentCoupon(ctx, tx, accountID, request.IdempotencyKey)
	if err == nil {
		if previous.Points != request.Points {
			return Coupon{}, false, ErrIdempotencyConflict
		}
		if err := tx.Commit(ctx); err != nil {
			return Coupon{}, false, fmt.Errorf("finish idempotent coupon request: %w", err)
		}
		return previous, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Coupon{}, false, fmt.Errorf("check previous coupon conversion: %w", err)
	}
	var keyAlreadyUsed bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM point_transactions
			WHERE account_id = $1 AND idempotency_key = $2
		)
	`, accountID, request.IdempotencyKey).Scan(&keyAlreadyUsed); err != nil {
		return Coupon{}, false, fmt.Errorf("check conversion idempotency key: %w", err)
	}
	if keyAlreadyUsed {
		return Coupon{}, false, ErrIdempotencyConflict
	}

	lots, total, err := loadAvailableLots(ctx, tx, accountID)
	if err != nil {
		return Coupon{}, false, err
	}
	if total < request.Points {
		return Coupon{}, false, ErrInsufficientPoints
	}

	code, err := newCode()
	if err != nil {
		return Coupon{}, false, fmt.Errorf("generate coupon code: %w", err)
	}

	remaining := request.Points
	consumed := make([]consumedLot, 0, len(lots))
	for _, lot := range lots {
		if remaining == 0 {
			break
		}
		allocated := lot.remaining
		if allocated > remaining {
			allocated = remaining
		}
		consumed = append(consumed, consumedLot{EarningTransactionID: lot.id.String(), Points: allocated})
		remaining -= allocated
	}
	consumedJSON, err := json.Marshal(consumed)
	if err != nil {
		return Coupon{}, false, fmt.Errorf("encode consumed point lots: %w", err)
	}

	var transactionID pgtype.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO point_transactions (
			account_id, transaction_type, points_delta, source_reference, idempotency_key, consumed_lots
		)
		VALUES ($1, 'redeem', $2, $3, $4, $5)
		RETURNING id
	`, accountID, -request.Points, code, request.IdempotencyKey, consumedJSON).Scan(&transactionID)
	if err != nil {
		return Coupon{}, false, fmt.Errorf("record point redemption: %w", err)
	}
	var couponID pgtype.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO issued_coupons (account_id, redemption_transaction_id, code, value_toman)
		VALUES ($1, $2, $3, $4)
		RETURNING id
	`, accountID, transactionID, code, request.Points*tomanPerPoint).Scan(&couponID)
	if err != nil {
		return Coupon{}, false, fmt.Errorf("save issued coupon: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Coupon{}, false, fmt.Errorf("commit coupon conversion: %w", err)
	}

	return Coupon{
		ID:         couponID.String(),
		Code:       code,
		Points:     request.Points,
		ValueToman: request.Points * tomanPerPoint,
	}, false, nil
}

func findIdempotentCoupon(ctx context.Context, tx pgx.Tx, accountID pgtype.UUID, key string) (Coupon, error) {
	var coupon Coupon
	var couponID pgtype.UUID
	var pointsDelta int64
	err := tx.QueryRow(ctx, `
		SELECT coupon.id, coupon.code, coupon.value_toman, txn.points_delta
		FROM point_transactions AS txn
		JOIN issued_coupons AS coupon ON coupon.redemption_transaction_id = txn.id
		WHERE txn.account_id = $1 AND txn.idempotency_key = $2
	`, accountID, key).Scan(&couponID, &coupon.Code, &coupon.ValueToman, &pointsDelta)
	if err != nil {
		return Coupon{}, err
	}
	coupon.ID = couponID.String()
	coupon.Points = -pointsDelta
	return coupon, nil
}

func loadAvailableLots(ctx context.Context, tx pgx.Tx, accountID pgtype.UUID) ([]earningLot, int64, error) {
	rows, err := tx.Query(ctx, `
		SELECT earning.id,
			(earning.points_delta - COALESCE(SUM((allocation.lot->>'points')::numeric), 0))::bigint AS remaining
		FROM point_transactions AS earning
		LEFT JOIN point_transactions AS consuming
			ON consuming.account_id = earning.account_id
			AND consuming.transaction_type IN ('redeem', 'expire')
		LEFT JOIN LATERAL jsonb_array_elements(consuming.consumed_lots) AS allocation(lot)
			ON allocation.lot->>'earning_transaction_id' = earning.id::text
		WHERE earning.account_id = $1
			AND earning.transaction_type = 'earn'
			AND earning.earned_at <= now()
			AND earning.expires_at > now()
		GROUP BY earning.id, earning.points_delta, earning.expires_at, earning.earned_at
		HAVING earning.points_delta - COALESCE(SUM((allocation.lot->>'points')::numeric), 0) > 0
		ORDER BY earning.expires_at, earning.earned_at, earning.id
	`, accountID)
	if err != nil {
		return nil, 0, fmt.Errorf("load available point lots: %w", err)
	}
	defer rows.Close()

	var lots []earningLot
	var total int64
	for rows.Next() {
		var lot earningLot
		if err := rows.Scan(&lot.id, &lot.remaining); err != nil {
			return nil, 0, fmt.Errorf("read available point lot: %w", err)
		}
		lots = append(lots, lot)
		if lot.remaining > math.MaxInt64-total {
			return nil, 0, errors.New("available point balance exceeds supported conversion size")
		}
		total += lot.remaining
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate available point lots: %w", err)
	}
	return lots, total, nil
}

func newCode() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return strings.ToUpper(hex.EncodeToString(raw[:])), nil
}

// RegisterRoutes adds the point-to-coupon conversion endpoint.
func RegisterRoutes(router fiber.Router, pool *pgxpool.Pool) {
	router.Post("/conversions", func(c fiber.Ctx) error {
		var request Request
		if err := json.Unmarshal(c.Body(), &request); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, "invalid JSON request body")
		}
		coupon, repeated, err := Convert(c.Context(), pool, request)
		if errors.Is(err, ErrInvalidRequest) {
			return fiber.NewError(fiber.StatusBadRequest, ErrInvalidRequest.Error())
		}
		if errors.Is(err, ErrAccountNotFound) {
			return fiber.NewError(fiber.StatusNotFound, ErrAccountNotFound.Error())
		}
		if errors.Is(err, ErrInsufficientPoints) {
			return fiber.NewError(fiber.StatusConflict, ErrInsufficientPoints.Error())
		}
		if errors.Is(err, ErrIdempotencyConflict) {
			return fiber.NewError(fiber.StatusConflict, ErrIdempotencyConflict.Error())
		}
		if err != nil {
			return fiber.NewError(fiber.StatusInternalServerError, "coupon conversion failed")
		}
		return c.JSON(response{Coupon: coupon, AlreadyIssued: repeated})
	})
}
