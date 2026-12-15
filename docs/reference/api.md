# API reference

The contract is [`apps/api/openapi.yaml`](../../apps/api/openapi.yaml) (OpenAPI 3.1). It is the single source of truth: handlers are written to it, the Go contract test validates test responses against it, and clients derive their schemas from it.

Base URL: `https://api.ambar.page`. All endpoints under `/v1` are versioned by path; `/healthz` is not.

| Method and path | Operation | Purpose |
| --- | --- | --- |
| `GET /healthz` | `getHealth` | Liveness check |
| `POST /v1/auth/email` | `requestSignInCode` | Email a sign-in code and link |
| `POST /v1/auth/email/verify` | `verifySignIn` | Exchange a code or link token for a session |
| `GET /v1/auth/session` | `getSession` | Who is signed in |
| `DELETE /v1/auth/session` | `signOut` | End the session |
| `GET /v1/billing` | `getBilling` | Read the local plan, subscription and cancellation flags |
| `POST /v1/billing/refresh` | `refreshBilling` | Send `{}` to recheck the signed-in account after Checkout |
| `POST /v1/billing/checkout` | `createCheckout` | Send `{}` to open Plus Checkout or manage an existing subscription |
| `POST /v1/billing/portal` | `createPortal` | Send `{}` to open the linked customer's portal |
| `POST /v1/billing/webhook` | `receiveStripeEvent` | Verify a Stripe snapshot and refresh the linked account. Returns 204 on success |

Conventions:

- Requests and responses are JSON. Errors are problem documents; see [errors.md](errors.md).
- Every response carries `X-Request-Id`; see [logs.md](logs.md).
- `/v1` responses are `Cache-Control: no-store` and require an allowed `Origin` from browsers.

Lint the file with `bun run lint:openapi`. Validate it against the OpenAPI schema and against the handlers with `bun run test:api`.

## Billing state

Seed is the default. Checkout links the signed-in user to a Stripe customer. The API reuses open sessions and selects the monthly price on the server. An existing subscription opens the portal, including when a payment needs attention.

The [webhook](../how-to/test-stripe.md) verifies the signature and timestamp against the raw body (up to 1 MiB). The API serializes work per account with a 30-second lease and reads current subscriptions for the configured price from Stripe. It commits the event ID and account state together. Duplicate IDs receive 204 without another Stripe read for 35 days. Older deliveries trigger a fresh read. Unknown customers and unrelated events receive 204.

The API returns optional UTC timestamps and a Stripe status alongside the local plan. It keeps Stripe customer, subscription, invoice and price IDs on the server.

| Field | Meaning |
| --- | --- |
| `subscriptionStatus` | Status of the selected subscription, including terminal states. A canceled or expired subscription permits a new checkout. |
| `currentPeriodStart`, `currentPeriodEnd` | The Stripe item period for the configured Plus price. A renewal can advance these dates before payment succeeds. |
| `accessUntil` | Exclusive end of confirmed access. Each read checks the database clock against this value. |
| `lastSyncedAt` | Most recent successful Stripe read committed to this account. |

An active subscription grants Plus when its paid invoice covers the same recurring item, price and period. Prorations do not extend access. A scheduled cancellation preserves the paid period. An immediate cancellation revokes access. A failed renewal preserves any remaining paid time for that subscription without adding grace days. After expiry the plan reads Seed until a successful renewal extends access.

The migration schedules existing accounts for a check and preserves their previous paid flag until the first successful sync. A provider failure leaves the last confirmed state intact. The browser return requests a refresh and cannot grant access. The refresh route reuses successful checks from the preceding 10 seconds and accepts up to 20 requests per minute per IP.

## Recovery

The API records a pending attempt before sending a create request. Stripe calls run outside SQL transactions. A short transaction checks lease ownership before saving the result. A process that loses ownership cannot overwrite a newer result.

The worker runs at startup and every 10 seconds. It considers up to 100 due accounts per pass. These are scheduling targets. A backlog or an outage can delay a check.

| State | Next scheduled check |
| --- | --- |
| Unfinished create request | Five minutes |
| Checkout awaiting a subscription | Every 20 seconds for 15 minutes, then every five minutes until the session expires |
| Incomplete subscription or active subscription without confirmed coverage | 30 seconds |
| Past due or active with expired access | Five minutes |
| Other synchronized accounts | Six hours or the end of paid access, whichever comes first |

After 23 hours, the API looks up the original attempt using customer metadata or the Checkout client reference. An unresolved lookup blocks automatic creation. See [Test Stripe locally](../how-to/test-stripe.md) for recovery checks.
