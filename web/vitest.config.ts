import { readFileSync } from "node:fs";
import { catalog } from "./catalog";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

export default defineConfig(({ mode }) => {
  const nodeOnly = mode === "unit";
  return {
    define: {
      ...catalog,
      __CODENAME_POSTGRES_TEST_PROFILE__: JSON.stringify(readFileSync(
        new URL("../internal/platform/managedpg/testdata/console.json", import.meta.url), "utf8",
      )),
      __CODENAME_TEMPLATE_SPECS__: JSON.stringify(["postgresql", "uptime-kuma", "umami"].map((name) =>
        readFileSync(new URL(`../docs/examples/template-${name}.json`, import.meta.url), "utf8"))),
    },
    esbuild: { jsx: "automatic" },
    resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
    test: {
      environment: nodeOnly ? "node" : "happy-dom",
      include: nodeOnly
        ? ["src/**/*.test.ts", "dev/**/*.test.ts"]
        : ["src/**/*.test.{ts,tsx}", "dev/**/*.test.ts", "test/**/*.test.ts"],
      setupFiles: nodeOnly ? [] : ["test/setup.ts"],
      restoreMocks: true,
    },
  };
});
