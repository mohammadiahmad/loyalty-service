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
-- redemption; allocations below identify the earning lots consumed.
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

-- Records which earned point entries were consumed by a redemption or expiration.
-- Application transactions must validate that the referenced entries have the
-- expected types and that the total allocated amount does not exceed the earning.
CREATE TABLE IF NOT EXISTS point_transaction_allocations (
    consuming_transaction_id UUID NOT NULL REFERENCES point_transactions(id),
    earning_transaction_id UUID NOT NULL REFERENCES point_transactions(id),
    points NUMERIC NOT NULL CHECK (points > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (consuming_transaction_id, earning_transaction_id),
    CHECK (consuming_transaction_id <> earning_transaction_id)
);

CREATE INDEX IF NOT EXISTS point_transaction_allocations_earning_idx
    ON point_transaction_allocations (earning_transaction_id);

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
