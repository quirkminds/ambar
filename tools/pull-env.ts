import { mkdtemp, readFile, rename, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const apiDir = fileURLToPath(new URL("../apps/api/", import.meta.url));

const envPath = join(apiDir, ".env.local");

const credentialKeys = new Set([
  "AUTH_SECRET",
  "GOOGLE_CLIENT_ID",
  "GOOGLE_CLIENT_SECRET",
  "GITHUB_CLIENT_ID",
  "GITHUB_CLIENT_SECRET",
  "RESEND_API_KEY",
  "R2_ENDPOINT",
  "R2_ACCESS_KEY_ID",
  "R2_SECRET_ACCESS_KEY",
  "R2_BUCKET",
]);

function selectCredentials(json: string, projectId: string) {
  let entries: unknown;

  try {
    entries = JSON.parse(json);
  } catch {
    throw new Error("Bitwarden returned invalid JSON.");
  }

  if (!Array.isArray(entries)) {
    throw new Error("Unexpected Bitwarden response.");
  }

  const credentials = new Map<string, string>();

  for (const entry of entries) {
    const { key, value, projectId: source } = entry ?? {};

    // oxlint-disable-next-line anti-slop/no-runtime-typeof -- Validate fields at the CLI JSON boundary.
    if (source !== projectId || typeof key !== "string" || typeof value !== "string") {
      throw new Error("Unexpected Bitwarden project or secret format.");
    }

    if (!credentialKeys.has(key)) {
      continue;
    }

    // Bun and godotenv share dollar escaping, but interpret escaped quotes and backslashes differently.
    if (credentials.has(key) || !value.trim() || /["\\\p{Cc}]/u.test(value)) {
      throw new Error(`Bitwarden key ${key} must have one non-empty single-line value without double quotes or backslashes.`);
    }

    credentials.set(key, `"${value.replace(/\$/g, "\\$&")}"`);
  }

  if (credentials.size === 0) {
    throw new Error("The Bitwarden project has no recognized API credentials.");
  }

  return credentials;
}

async function readLocalEnv() {
  try {
    return await readFile(envPath, "utf8");
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") {
      return await readFile(join(apiDir, ".env.example"), "utf8");
    }

    throw error;
  }
}

function mergeCredentials(current: string, credentials: Map<string, string>) {
  const missing = new Map(credentials);
  // A quoted local value can contain lines that look like assignments.
  const assignments = /^([ \t]*(?:export[ \t]+)?([A-Za-z_][\w.]*)[ \t]*[=:][ \t]*)("[\s\S]*?(?<!\\)"|'[\s\S]*?(?<!\\)'|[^\r\n]*)/gm;

  const updated = current.replace(assignments, (_match, prefix: string, key: string, value: string) => {
    const quote = value[0];
    const quoted = quote === '"' || quote === "'";

    if (quoted && (value.length < 2 || !value.endsWith(quote))) {
      throw new Error("Close the unterminated quoted value in .env.local before pulling.");
    }

    const replacement = credentials.get(key);

    if (replacement === undefined) {
      return prefix + value;
    }

    missing.delete(key);

    const comment = quoted ? "" : value.match(/[ \t]+#.*$|^#.*$/)?.[0];

    return prefix + replacement + (comment?.startsWith("#") ? ` ${comment}` : comment ?? "");
  });

  if (missing.size === 0) {
    return updated;
  }

  const eol = current.includes("\r\n") ? "\r\n" : "\n";
  const separator = updated && !updated.endsWith("\n") ? eol : "";
  const additions = Array.from(missing, ([key, value]) => `${key}=${value}`).join(eol);

  return updated + separator + additions + eol;
}

async function pull() {
  const projectId = process.env.BWS_PROJECT_ID?.trim().toLowerCase() ?? "";

  if (!process.env.BWS_ACCESS_TOKEN?.trim() || !/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(projectId)) {
    throw new Error("Set BWS_ACCESS_TOKEN and BWS_PROJECT_ID for the development project.");
  }

  const cli = Bun.which("bws");

  if (!cli) {
    throw new Error("Install the Bitwarden Secrets Manager CLI (bws) and add it to PATH.");
  }

  const child = Bun.spawn([cli, "secret", "list", projectId, "--output", "json"], {
    stdout: "pipe",
    stderr: "ignore",
    signal: AbortSignal.timeout(30_000),
  });

  const [exit, json] = await Promise.all([child.exited, child.stdout.text()]);

  if (exit !== 0) {
    throw new Error("Bitwarden pull failed. Check the token, project access and CLI server configuration.");
  }

  const credentials = selectCredentials(json, projectId);
  const updated = mergeCredentials(await readLocalEnv(), credentials);

  const temporaryDir = await mkdtemp(join(apiDir, ".env.bitwarden-"));
  const temporaryFile = join(temporaryDir, ".env.local");

  try {
    await writeFile(temporaryFile, updated, { mode: 0o600 });
    await rename(temporaryFile, envPath);
  } finally {
    await rm(temporaryDir, { recursive: true, force: true });
  }

  console.log(`Updated ${credentials.size} development settings. Restart the API to use them.`);
}

await pull();
