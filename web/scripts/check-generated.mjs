// Confirms src/api/schema.d.ts is exactly what openapi-typescript produces
// from the committed OpenAPI document, so the client never drifts from the
// contract. Regenerate with `npm run generate`.
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const dir = mkdtempSync(join(tmpdir(), "codename-web-"));
try {
  const out = join(dir, "schema.d.ts");
  execFileSync(
    process.execPath,
    ["node_modules/openapi-typescript/bin/cli.js", "../api/openapi/openapi.yaml", "--default-non-nullable", "false", "-o", out],
    { stdio: ["ignore", "ignore", "inherit"] },
  );
  if (readFileSync(out, "utf8") !== readFileSync("src/api/schema.d.ts", "utf8")) {
    console.error("src/api/schema.d.ts is stale; run `npm run generate`.");
    process.exit(1);
  }
  console.log("schema.d.ts matches api/openapi/openapi.yaml");
} finally {
  rmSync(dir, { recursive: true, force: true });
}
