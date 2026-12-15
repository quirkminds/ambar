# Ambar

> Your mind, kept in sync.

Ambar keeps photos, short clips and links so you can find them again on any device.

## Quick start

Install the [requirements](#requirements), start Docker and run these commands from the repository root:

```sh
bun run setup
bun run dev
```

Open the [local site](http://localhost:4321), select **Sign in** and enter any test email and the code `123456`. With the default settings, you can explore the sample library right away.

Follow the [local development guide](docs/how-to/run-locally.md) to run a single service, manage Postgres, test sign-in against the real API or pull team credentials from Bitwarden.
Once the site is running, open the [local setup guide in the docs viewer](http://localhost:4321/dev/docs/how-to/run-locally) to copy commands and switch themes.

## Requirements

- [Bun](https://bun.sh) 1.4.2, pinned in `package.json`. Use Bun for JavaScript dependencies and commands.
- [Node.js](https://nodejs.org) 22.12 or later. Astro's CLI uses Node.
- [Go](https://go.dev) 1.27. The API uses Go modules.
- [Docker](https://docs.docker.com/get-docker/) with Docker Compose for local Postgres.

## Structure

| Path | What goes here |
| --- | --- |
| `apps/web` | Public site built with Astro and React |
| `apps/app` | Web app built with Vite, React and React Router |
| `apps/api` | Go API backed by Postgres. It deploys to a VPS |
| `packages/ui` | Shared React components, screens and design tokens |
| `packages/core` | Shared types and logic for moments, auth and uploads |
| `tools/oxlint/anti-slop` | Additional lint rules |

Keep workspace packages directly under `apps/` or `packages/`. See [AGENTS.md](AGENTS.md) for project conventions.

## Before opening a pull request

With Postgres running, run the same checks used in [CI](.github/workflows/ci.yml):

```sh
bun run typecheck
bun run lint
bun run build
bun run --filter @ambar/core test
bun run test:api
bun run lint:openapi
```

CI also scans Git history with gitleaks. Record confirmed false positives in `.gitleaksignore`.

## Docs

The [documentation index](docs/README.md) links to guides, references and decisions. The [OpenAPI contract](apps/api/openapi.yaml) defines the API.

## UI development

Use Tailwind utilities and the design tokens in `packages/ui/src/styles/globals.css`. Ambar uses Figtree for body text, Averia Sans Libre 700 for headings and Phosphor for icons.

Add shadcn components using the config in `apps/app`. They land in `packages/ui`:

```sh
bunx --bun shadcn@latest add dialog -c apps/app
```

## Website build information

The footer shows the version from `apps/web/package.json`. When a commit is available, it also shows its first seven characters. Set `BUILD_COMMIT` to supply the commit at build time. Otherwise, the build reads it from Git.
