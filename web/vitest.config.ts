import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

export default defineConfig(({ mode }) => {
  const nodeOnly = mode === "unit";
  return {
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
