# Agent guidance

## Product context

This is a loyalty service for both passengers and drivers in a ride-hailing system. It should track points earned from rides, expose a way to retrieve a user's total points, and support converting points into coupons.

Both the passenger and driver earn points for a completed ride. For the current Iran-based setup, ride fares are represented in Toman and points are calculated using `ceil(fare in Toman × 10% ÷ 1000)` (equivalently `ceil(fare in Toman ÷ 10,000)`), rounding any fractional result up to the next whole point. Preserve this unit and formula; do not silently substitute another one.

Points expire. The expiration duration is not fixed permanently and may change for points earned later. Select the applicable earning/expiration policy using the ride's finish time, even if its event is processed later. Store that effective time and the resulting expiry on each earning entry. Do not apply a new expiration policy retroactively to previously earned points unless explicitly required.

The service is written in Go and uses Fiber for HTTP. Organize application code using a vertical-slice architecture: group code by feature/use case so each slice contains the pieces needed for that behavior, following concrete repository conventions as they are established. The README does not yet describe setup instructions, and there is not yet a Go module or application code.

## Product and API guidance

- Support both passenger and driver accounts; follow the existing identity model when one is introduced rather than assuming a shared identifier format.
- The points read API reports the current spendable balance: unexpired earned points minus points allocated to redemptions or expirations.
- Keep point earning and expiration records sufficiently distinct to handle different expiration policies over time and to support accurate balances.
- Support converting either part or all of a user's available points to a coupon. A redemption records only the points spent; unspent points remain available subject to their own expiration. Consume the soonest-expiring points first.
- The specified conversion value is 1,000 points = 5,000 Toman (5 Toman per point). The initial implementation issues a local coupon code because no external coupon service has been identified; replace that adapter if an existing coupon issuer is selected. Coupon eligibility and any coupon expiration policy are not specified; do not invent them.
- For each eligible completed ride, award the calculated points separately to both the passenger and driver.
- Calculate points with ceiling rounding in Toman: `ceil(fare in Toman × 10% ÷ 1000)`. Use ride finish time to choose the applicable earning and expiration policy, not event processing time.

## Working in this repository

- Read the existing code and documentation before making changes, and follow established patterns when they appear.
- Use Go and Fiber for service code and HTTP endpoints. Keep feature-specific behavior together by vertical slice rather than organizing the whole application into broad technical-layer directories.
- Keep changes focused on the requested task. Avoid adding dependencies or scaffolding unless the task calls for them.
- Do not assume unspecified business rules, such as expiration durations, coupon eligibility, coupon expiration, or whether expired points count in the total.
- Do not commit secrets. Keep local environment files such as `.env` out of version control.
- When the project gains build, test, or lint instructions, use the commands documented by the project. Do not claim checks passed unless they were run.
- Update the README when adding setup or usage requirements that contributors need to know.
