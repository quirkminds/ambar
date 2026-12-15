-- +goose Up
ALTER TABLE billing_jobs ADD COLUMN fast_until timestamptz;
UPDATE billing_jobs SET fast_until = now() + interval '15 minutes'
WHERE checkout_until > now();

-- +goose Down
ALTER TABLE billing_jobs DROP COLUMN fast_until;
