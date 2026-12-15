# Environment variables

Use this reference to configure the API. For a first run, follow the [local development guide](../how-to/run-locally.md).

For development, `bun run setup` creates `apps/api/.env.local` from `apps/api/.env.example` if the local file is missing. Variables already set in the process environment take precedence. On the VPS, set the variables in the service environment. If a required variable is missing, the API names it and stops.

## API settings

| Variable | Required | Purpose |
| --- | --- | --- |
| `ADDR` | yes | Listen address. On the VPS keep it on `127.0.0.1`: the Cloudflare Tunnel is the only way in |
| `DATABASE_URL` | yes | PostgreSQL DSN. The `compose.yaml` database is `ambar_dev` |
| `APP_URL` | yes | The app that opens the email link. An `https` URL means production: `AUTH_SECRET`, `RESEND_API_KEY` and `MAIL_FROM` become required and the cookie becomes `__Host-session` |
| `API_URL` | with a provider | Public base URL of the API, exactly as registered at the providers. Redirect URI: `API_URL/v1/auth/oauth/<provider>/callback` |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | no | Google sign-in (web client). Both or neither; neither turns Google off |
| `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` | no | GitHub sign-in (OAuth app). Both or neither; neither turns GitHub off |
| `ALLOWED_ORIGINS` | yes | Comma-separated browser origins allowed to call `/v1` and to be used as `returnTo` |
| `AUTH_SECRET` | production | Keys the code and token hashes; 32+ random characters. Development generates one per run when unset |
| `RESEND_API_KEY` | production | Email provider. Unset: sign-in emails are printed to the console |
| `MAIL_FROM` | production | Sender; its domain must be verified in Resend |
| `TRUST_PROXY` | no | `true` only when the Cloudflare Tunnel is the only way in; the client IP then comes from `CF-Connecting-IP` |
| `LOG_FORMAT` | no | `text` (default) or `json` for the log collector on the VPS |
| `R2_ENDPOINT` | production | The bucket's S3 endpoint for its jurisdiction: `https://<account>.eu.r2.cloudflarestorage.com`. With the three below, all or none; none turns uploads off (development only, they answer `storage-unavailable`) |
| `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY` | production | The bucket's R2 access key pair (Object Read & Write on that bucket only). See [Set up media storage](../how-to/set-up-media-storage.md) |
| `R2_BUCKET` | production | The bucket for this environment, a non-production one while developing ([Set up media storage](../how-to/set-up-media-storage.md)) |

Keep this table and `.env.example` in step with `main.go`.

`STRIPE_SECRET_KEY`, `STRIPE_WEBHOOK_SECRET` and `STRIPE_PRICE_PLUS_MONTHLY` configure billing. Leave all three empty to disable it; a partial set prevents startup. Use matching test or live values. See [Test Stripe locally](../how-to/test-stripe.md).

## Bitwarden pull

The [team credential pull](../how-to/run-locally.md#pull-team-credentials) reads `BWS_PROJECT_ID` and `BWS_ACCESS_TOKEN` from your shell. In Bitwarden, use the exact variable names from the table for the OAuth provider pairs, `AUTH_SECRET`, `RESEND_API_KEY` and the four R2 settings. Use non-empty values on one line, without double quotes or backslashes.
