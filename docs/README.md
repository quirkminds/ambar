# Ambar docs

Start with [Run the project locally](how-to/run-locally.md) to set up Ambar and try the sample library.

These docs live alongside the code. Update them in the same pull request when behavior changes. The folders follow [Diátaxis](https://diataxis.fr).

| Folder | Job | Read it when you want to… |
| --- | --- | --- |
| `tutorials/` | Learning | Build something end to end for the first time |
| `how-to/` | Tasks | Get a specific thing done (run, deploy, add an endpoint) |
| `reference/` | Facts | Look up an endpoint, an error code, a log field or a variable |
| `explanation/` | Understanding | Learn why the system is shaped the way it is |
| `decisions/` | History | See which options were weighed and which one won ([MADR](https://adr.github.io/madr/)) |

Sources of truth:

- The API contract is [`apps/api/openapi.yaml`](../apps/api/openapi.yaml) (OpenAPI 3.1). `reference/api.md` only points at it; never describe an endpoint by hand elsewhere.
- Errors are listed in [`reference/errors.md`](reference/errors.md), log fields in [`reference/logs.md`](reference/logs.md), environment variables in [`reference/environment.md`](reference/environment.md).
- [`explanation/overview.md`](explanation/overview.md) separates the running system from the target media architecture; the linked diagram is a roadmap, not a deployment inventory.
- Agent instructions live in [`AGENTS.md`](../AGENTS.md) at the root. It stays short and links here for depth.

Personal, unpublished notes go in `docs/local/`, which Git ignores.

Writing rules are in [`style.md`](style.md). The same Markdown is meant to be published later (an Astro Starlight site under `apps/docs` can render these folders and the OpenAPI file without rewriting them), so write every page as if a stranger will read it.
