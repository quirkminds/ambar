\echo Seeding the local demo account

BEGIN;

INSERT INTO users (email, email_verified_at)
VALUES ('demo@example.test', now())
ON CONFLICT (email) DO NOTHING;

INSERT INTO vaults (personal_of, storage_limit_bytes)
SELECT id, 2147483648 FROM users WHERE email = 'demo@example.test'
ON CONFLICT (personal_of) DO NOTHING;

INSERT INTO vault_members (vault_id, user_id, role)
SELECT id, personal_of, 'owner' FROM vaults
WHERE personal_of = (SELECT id FROM users WHERE email = 'demo@example.test')
ON CONFLICT (vault_id, user_id) DO NOTHING;

COMMIT;

\echo Demo account ready at demo@example.test
