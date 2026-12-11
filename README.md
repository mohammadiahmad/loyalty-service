# loyalty-service

## Summary

This Go service tracks loyalty points for ride-hailing passengers and drivers. It awards points to both participants when a completed ride is processed, using the ride's finish time to select its earning and expiration policy. The API reports spendable points and lets users convert some or all of their balance into locally issued coupons. Redemptions consume the soonest-expiring points first, with the consumed earning lots recorded on the redemption entry.

## Load a fake completed ride

Start PostgreSQL, then load the sample event with Make. The fixture uses a fare of 250,000 Toman, which earns 25 points for each participant under `ceil(fare × 10% ÷ 1000)`.

```sh
make db-up
make load-ride-event EXPIRATION_DAYS=30
```

The 30-day duration is only a mock policy supplied to the loader; choose the value you want to simulate. `make load-ride-event` initializes the schema, then loads the fixture. The loader stores the ride finish time as `earned_at` and awards points to both the passenger and driver in one transaction. It is safe to run the same fixture repeatedly: its `event_id` is used as the idempotency key. Change the fixture's `event_id` to simulate a new ride. Use `EVENT_FILE=path/to/event.json` to load a different event.

## Read a points balance

Start the local API and development console with `make run` (or `make api`), then open `http://127.0.0.1:8080`. The console can submit a fake completed ride to create passenger/driver accounts and award their points, display both balances, read a balance for an entered account ID, and convert available points into a coupon.

After loading the fixture above, request the spendable balance directly with:

```sh
curl http://127.0.0.1:8080/api/v1/points/passenger/passenger-demo-001
```

The endpoint returns the sum of unexpired earned points and adjustments, minus points consumed by redemptions or expirations. It returns zero when the account has no point entries. The local development console and mock ride creation endpoint are enabled only when the server has `APP_ENV=development`; the Makefile sets this automatically. The API binds to localhost and has no authentication; add the service's authentication and ownership checks before exposing it beyond local development.

## Convert points to a coupon

The local console can convert an available point amount into a locally issued coupon at 5 Toman per point. The conversion uses earliest-expiring points first and records the consumed earning lots on the redemption entry, alongside the coupon, in one database transaction. Keeping that link lets balance calculations remain correct when an earning lot expires after points from it were redeemed. For example, 1,000 points creates a 5,000 Toman coupon.

The API endpoint is `POST /api/v1/coupons/conversions`:

```sh
curl -X POST http://127.0.0.1:8080/api/v1/coupons/conversions \
  -H 'Content-Type: application/json' \
  -d '{"owner_type":"passenger","owner_id":"passenger-demo-001","points":1000,"idempotency_key":"conversion-demo-001"}'
```

The response contains the coupon code and value. Reuse the same `idempotency_key` to safely retry the same conversion.

PostgreSQL runs `init.sql` automatically only when it initializes an empty data volume. If the database was started before the SQL file was mounted, apply it once with:

```sh
docker compose exec -T db psql -U loyalty -d loyalty < init.sql
```
