# Run the project locally

Use this guide to start Ambar, try the sample library and connect the local API when you need it.

## Requirements

- Bun 1.4.2, Node.js 22.12 or later and Go 1.27.
- Docker with Docker Compose. Start Docker before running setup.

## Start Ambar

1. From the repository root, run:

   ```sh
   bun run setup
   bun run dev
   ```

   `setup` installs dependencies, creates missing `.env.local` files from the examples and waits for Postgres. You can rerun it without changing your existing `.env.local` files. `dev` starts all three services. The API applies pending migrations at startup.
2. Open the [public site](http://localhost:4321) and select **Sign in**. Use any test email and the code `123456` to explore the sample library. The library starts with sample moments and collections after each reload.

> [!TIP]
> The example settings are enough to get started. Follow the real API steps below when you need to test sign-in or work on the backend.

| Service | Local address | Run on its own |
| --- | --- | --- |
| Public site | [localhost:4321](http://localhost:4321) | `bun run dev:web` |
| Web app | [localhost:5173](http://localhost:5173) | `bun run dev:app` |
| API | `http://localhost:8080` | `bun run dev:api` |

Open the [documentation viewer](http://localhost:4321/dev/docs/how-to/run-locally) to copy command blocks and individual table values. Use the theme menu to switch between light, dark and system appearance.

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

1. Install the [Bitwarden Secrets Manager CLI](https://bitwarden.com/help/secrets-manager-cli/) (`bws`). If your team uses Bitwarden's EU cloud, run:

   ```sh
   bws config server-base https://vault.bitwarden.eu
   ```

2. Export `BWS_PROJECT_ID` and `BWS_ACCESS_TOKEN` in your local shell configuration, such as `~/.zshrc`. Keep both outside the repository. Use the development project's UUID and a machine account with read access limited to that project.
3. From the repository root, run the pull, then restart the API.

   ```sh
   bun run env:pull
   ```

> [!IMPORTANT]
> A pull replaces any local edit to a key that Bitwarden supplies. It keeps all other settings. If you remove a key from Bitwarden, remove it from `.env.local` as well to disable it locally.

The pull adds any missing supported keys to `apps/api/.env.local`. If the file is missing, it starts from `.env.example`. For supported keys and the accepted value format, see the [environment reference](../reference/environment.md#bitwarden-pull).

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

> [!CAUTION]
> Reset permanently deletes the local Postgres data. To stop Postgres and keep your data, use `bun run db:down`.

1. Stop `dev`.
2. Run `bun run db:reset`.
3. Run `bun run dev` or `bun run db:migrate` to recreate the schema. Run the seed again if you need the demo account.

## Check your changes

Keep Postgres running and run these checks before opening a pull request:

```sh
bun run typecheck
bun run lint
bun run build
bun run --filter @ambar/core test
bun run test:api
bun run lint:openapi
```

To run only the Go tests that can run without the database, use `go test -short ./...` from `apps/api`.
