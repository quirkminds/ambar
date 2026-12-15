-- +goose Up
ALTER TABLE billing_accounts
    ADD COLUMN subscription_status text,
    ADD COLUMN current_period_start timestamptz,
    ADD COLUMN current_period_end timestamptz,
    ADD COLUMN price_id text,
    ADD COLUMN last_synced_at timestamptz,
    ADD COLUMN last_paid_invoice_id text,
    ADD COLUMN access_until timestamptz,
    ADD CONSTRAINT billing_period_order CHECK (current_period_end > current_period_start);

-- A saved Checkout session can still be awaiting payment after creation finishes.
ALTER TABLE billing_jobs ADD COLUMN checkout_until timestamptz;
UPDATE billing_jobs j SET retry_at = now(),
    checkout_until = CASE WHEN a.checkout_id <> '' AND a.subscription_id IS NULL
        THEN now() + interval '15 minutes' END
FROM billing_accounts a WHERE j.user_id = a.user_id AND NOT j.pending;

-- +goose Down
ALTER TABLE billing_jobs DROP COLUMN checkout_until;
ALTER TABLE billing_accounts
    DROP COLUMN subscription_status,
    DROP COLUMN current_period_start,
    DROP COLUMN current_period_end,
    DROP COLUMN price_id,
    DROP COLUMN last_synced_at,
    DROP COLUMN last_paid_invoice_id,
    DROP COLUMN access_until;
