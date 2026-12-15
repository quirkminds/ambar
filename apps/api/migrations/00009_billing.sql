-- +goose Up
CREATE TABLE billing_accounts (
    user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    customer_id text UNIQUE NOT NULL,
    checkout_id text NOT NULL DEFAULT '',
    subscription_id text,
    paid boolean NOT NULL DEFAULT false,
    cancel_at_period_end boolean NOT NULL DEFAULT false
);

-- +goose Down
DROP TABLE billing_accounts;
