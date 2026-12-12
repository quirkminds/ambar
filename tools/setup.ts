import { constants } from "node:fs";
import { copyFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../", import.meta.url));

async function run(command: string[], cwd = root) {
  const child = Bun.spawn(command, { cwd, stdin: "inherit", stdout: "inherit", stderr: "inherit" });

  if (await child.exited !== 0) {
    throw new Error(`${command.join(" ")} failed`);
  }
}

async function setup() {
  for (const tool of ["node", "go", "docker"]) {
    if (!Bun.which(tool)) {
      throw new Error(`Install ${tool} before running setup. See the requirements in README.md.`);
    }
  }

  try {
    await run(["docker", "compose", "version"]);
    await run(["docker", "info", "--format", "{{.ServerVersion}}"]);
  } catch {
    throw new Error("Start Docker and make sure Docker Compose is available, then rerun bun run setup.");
  }

  await run(["bun", "install", "--frozen-lockfile"]);
  await run(["go", "mod", "download"], `${root}apps/api`);

  for (const app of ["api", "app", "web"]) {
    const path = `apps/${app}/.env.local`;

    try {
      await copyFile(`${root}apps/${app}/.env.example`, `${root}${path}`, constants.COPYFILE_EXCL);
      console.log(`Created ${path}`);
    } catch (error) {
      if (error instanceof Error && "code" in error && error.code === "EEXIST") {
        console.log(`Kept ${path}`);
        continue;
      }

      throw error;
    }
  }

  await run(["bun", "run", "db:up"]);
  console.log("Ready. Run bun run dev to start Ambar.");
}

await setup();
