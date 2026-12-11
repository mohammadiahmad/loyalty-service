-- A point account belongs to a passenger or driver managed by another service.
CREATE TABLE IF NOT EXISTS point_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_type TEXT NOT NULL CHECK (owner_type IN ('passenger', 'driver')),
    owner_id TEXT NOT NULL CHECK (length(owner_id) > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (owner_type, owner_id)
);

-- Entries form the auditable point ledger. Each earning entry stores the expiry
-- policy result that applied when those points were awarded. A redemption's
-- negative points_delta is only the amount spent, so it may be a partial balance
-- redemption; consumed_lots records the earning lots it consumed.
CREATE TABLE IF NOT EXISTS point_transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id UUID NOT NULL REFERENCES point_accounts(id),
    transaction_type TEXT NOT NULL CHECK (
        transaction_type IN ('earn', 'redeem', 'expire', 'adjustment')
    ),
    points_delta NUMERIC NOT NULL CHECK (points_delta <> 0),
    earned_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    source_reference TEXT,
    idempotency_key TEXT,
    consumed_lots JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(consumed_lots) = 'array'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (transaction_type = 'earn' AND points_delta > 0 AND earned_at IS NOT NULL AND expires_at IS NOT NULL)
        OR (transaction_type <> 'earn' AND earned_at IS NULL AND expires_at IS NULL)
    ),
    CHECK (
        transaction_type NOT IN ('redeem', 'expire') OR points_delta < 0
    ),
    UNIQUE (account_id, idempotency_key)
);

-- Keep this initialization script usable for a database volume created before
-- earned_at was added to the schema.
ALTER TABLE point_transactions
    ADD COLUMN IF NOT EXISTS earned_at TIMESTAMPTZ;

UPDATE point_transactions
SET earned_at = created_at
WHERE transaction_type = 'earn' AND earned_at IS NULL;

CREATE INDEX IF NOT EXISTS point_transactions_account_created_idx
    ON point_transactions (account_id, created_at DESC);

CREATE INDEX IF NOT EXISTS point_transactions_unexpired_earnings_idx
    ON point_transactions (account_id, expires_at)
    WHERE transaction_type = 'earn';

-- Migrate historical allocations into the consuming ledger entries before
-- removing the allocation table. The JSON array contains earning_transaction_id
-- and points pairs for each consumed earning lot.
ALTER TABLE point_transactions
    ADD COLUMN IF NOT EXISTS consumed_lots JSONB NOT NULL DEFAULT '[]'::jsonb;

DO $$
BEGIN
    IF to_regclass('public.point_transaction_allocations') IS NOT NULL THEN
        UPDATE point_transactions AS consuming
        SET consumed_lots = allocations.lots
        FROM (
            SELECT consuming_transaction_id,
                jsonb_agg(jsonb_build_object(
                    'earning_transaction_id', earning_transaction_id,
                    'points', points
                ) ORDER BY earning_transaction_id) AS lots
            FROM point_transaction_allocations
            GROUP BY consuming_transaction_id
        ) AS allocations
        WHERE consuming.id = allocations.consuming_transaction_id;

        DROP TABLE point_transaction_allocations;
    END IF;
END $$;

-- Coupons are issued locally for point conversions. A separate service can be
-- integrated later if coupon ownership moves outside the loyalty service.
CREATE TABLE IF NOT EXISTS issued_coupons (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id UUID NOT NULL REFERENCES point_accounts(id),
    redemption_transaction_id UUID NOT NULL UNIQUE REFERENCES point_transactions(id),
    code TEXT NOT NULL UNIQUE,
    value_toman BIGINT NOT NULL CHECK (value_toman > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS issued_coupons_account_created_idx
    ON issued_coupons (account_id, created_at DESC);
