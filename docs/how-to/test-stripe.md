# Test Stripe locally

Use Stripe's sandbox to check a monthly upgrade, the customer portal and cancellation without moving money.

1. Select the Ambar sandbox. Create or reuse the Plus recurring price at €7.99 per month with inclusive tax behavior. Configure the default portal for payment method updates, invoice history and cancellation at period end.
2. Run the listener and keep it open.

   ```sh
   stripe listen -p ambar --forward-to http://localhost:8080/v1/billing/webhook \
     --events checkout.session.completed,checkout.session.async_payment_succeeded,checkout.session.async_payment_failed,invoice.paid,invoice.payment_failed,customer.subscription.created,customer.subscription.updated,customer.subscription.deleted,customer.subscription.paused,customer.subscription.resumed
   ```

3. Set the three [Stripe variables](../reference/environment.md) in `apps/api/.env.local`. Use the listener's signing secret, the sandbox server key and the monthly price ID. Set `VITE_API_URL` in `apps/app/.env.local` to `http://localhost:8080`.
4. Start PostgreSQL, run `bun run dev:api` and `bun run dev:app` in separate terminals, and sign in. In **Settings → Plan**, choose **Upgrade to Plus**.
5. Check the monthly amount. Use a [Stripe test card](https://docs.stripe.com/testing) to complete Checkout. Expect a 204 in the listener and Plus in Settings. If the plan stays on Seed, check the signing secret and the price ID. Resend a failed event after fixing the configuration.
6. Choose **Manage subscription** and schedule cancellation. Return to Settings and check that Plus remains active. End the test subscription immediately in the sandbox to verify the return to Seed.
7. To test a lost event, stop the CLI listener and complete another sandbox checkout. Close Checkout before returning to Settings to isolate the worker. Check `GET /v1/billing` with the same session. Expect Plus, an updated `lastSyncedAt` and an `accessUntil` within the paid period. Restart the listener.
8. Run `bun run test:api` to check the contract and lifecycle against PostgreSQL and a local Stripe test server.

Before accepting live payments, configure the live price, portal and an HTTPS destination at `/v1/billing/webhook` for the same events. Use that destination's signing secret and keep live and sandbox data separate. Review [Stripe Tax](https://docs.stripe.com/tax/checkout) separately. Inclusive pricing alone does not turn on automatic tax calculation.

## Verify recovery

1. Give the restricted sandbox key permission to list customers, Checkout Sessions, subscriptions and invoice lines as well as create them. The lookup uses the email to narrow the customer list and requires an exact attempt metadata match.
2. Run `bun run test:api` against a development database. The recovery test terminates a child process during a simulated Stripe request, advances the stored timestamps and verifies recovery with the original attempt. It also checks a deferred PostgreSQL constraint failure at commit.
3. For repeated reconciliation warnings, inspect the affected user's `billing_jobs` row and the matching Stripe request logs. Compare `attempt` against customer metadata `ambar_attempt` or Checkout `client_reference_id`. Verify the account, environment and subscription before intervening.
4. Restore missing permissions or connectivity and let the worker retry. If the operation remains ambiguous, keep creation blocked and investigate with Stripe before resetting any state. Deleting a pending attempt can cause duplicate purchases.
