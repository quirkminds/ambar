# Run the project locally

Use this guide to start Ambar, try the sample library and connect the local API when you need it.

## Start Ambar

1. Install the [requirements](../../README.md#requirements) and start Docker.
2. From the repository root, run:

   ```sh
   bun run setup
   bun run dev
   ```

   `setup` installs dependencies, creates missing `.env.local` files from the examples and waits for Postgres. You can rerun it without changing your existing `.env.local` files. `dev` starts all three services. The API applies pending migrations at startup.
3. Open the [public site](http://localhost:4321) and select **Sign in**. Use any test email and the code `123456` to explore the sample library with the default settings. The library starts with sample moments and collections after each reload.

| Service | Local address | Run on its own |
| --- | --- | --- |
| Public site | [localhost:4321](http://localhost:4321) | `bun run dev:web` |
| Web app | [localhost:5173](http://localhost:5173) | `bun run dev:app` |
| API | `http://localhost:8080` | `bun run dev:api` |

## Test sign-in against the API

1. Add these values to the two frontend files:

   | File | Setting |
   | --- | --- |
   | `apps/web/.env.local` | `PUBLIC_API_URL=http://localhost:8080` |
   | `apps/app/.env.local` | `VITE_API_URL=http://localhost:8080` |

2. Restart `bun run dev`.
3. Sign in using an email address. With `RESEND_API_KEY` unset, find the one-time code in the API console. If Resend is enabled, use an inbox you can access. You can use `demo@example.test` with console sign-in if you ran `bun run db:seed`.

The API handles sign-in and stores accounts in Postgres. The app still displays sample moments and collections.

## Pull team credentials

Use Bitwarden for development integrations that need shared credentials, such as Google or GitHub sign-in, Resend and R2. You can run Ambar and test email sign-in locally using the example settings.

1. Install the [Bitwarden Secrets Manager CLI](https://bitwarden.com/help/secrets-manager-cli/) (`bws`). Configure it for your region. For Bitwarden's EU cloud, run `bws config server-base https://vault.bitwarden.eu`.
2. Export `BWS_PROJECT_ID` and `BWS_ACCESS_TOKEN` in your local shell configuration, such as `~/.zshrc`. Keep both outside the repository. Use the development project's UUID and a machine account with read access limited to that project.
3. From the repository root, run `bun run env:pull`, then restart the API.

The pull updates supported keys in `apps/api/.env.local` and adds any that are missing. It keeps all other settings. On the next pull, a shared value replaces any local edit to the same key. Removing a key in Bitwarden leaves the local copy in place. To disable it locally, remove the key from `.env.local`.

If `.env.local` does not exist, the pull starts from `.env.example`. For supported keys and the accepted value format, see the [environment reference](../reference/environment.md).

## Work with the database

Run these commands from the repository root.

| Command | When to use it |
| --- | --- |
| `bun run db:up` | Start local Postgres. `setup` already does this |
| `bun run db:down` | Stop Postgres and keep its data |
| `bun run db:migrate` | Apply pending migrations without starting the API. It uses `DATABASE_URL` |
| `bun run db:seed` | After migrating, create the demo account and its vault. You can rerun it without duplicates |
| `bun run db:reset` | **Erase all data in the local Docker database** and start with an empty one |

To reset the database:

1. Stop `dev`.
2. Run `bun run db:reset`.
3. Run `bun run dev` or `bun run db:migrate` to recreate the schema. Run the seed again if you need the demo account.

## Check your changes

Follow the [pull request checklist](../../README.md#before-opening-a-pull-request). Keep Postgres running for `bun run test:api`. To run only the Go tests that can run without the database, use `go test -short ./...` from `apps/api`.
