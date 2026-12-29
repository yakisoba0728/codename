import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { catalog } from "./catalog";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig, type Plugin, type PluginOption, type UserConfig } from "vite";

// The development server forwards REST calls to a running control plane so the
// browser talks to a single origin. CODENAME_API_ORIGIN must be the control
// plane's management origin: the API accepts only that Host and Origin
// (internal/cp/rest/middleware/origin.go), so the proxy presents both. The
// management CA is trusted through NODE_EXTRA_CA_CERTS (README).
const target = process.env.CODENAME_API_ORIGIN ?? "https://127.0.0.1:7400";

// The packages allowed in the shipped bundle (ruling web-ui-v02, 2026-12-14
// supplements); check-licenses.mjs holds the lock file to the same list.
// Everything else in node_modules is build or test tooling.
interface RuntimePackages {
  react: string[];
  ui: string[];
  fonts: string[];
}
const runtime = JSON.parse(
  readFileSync(new URL("./scripts/runtime-packages.json", import.meta.url), "utf8"),
) as RuntimePackages;
const REACT = new Set(runtime.react);
const UI = new Set(runtime.ui);
const FONTS = new Set(runtime.fonts);

/** The package a module id belongs to (the innermost node_modules entry), or undefined for project files. */
function packageOf(id: string): string | undefined {
  return /.*[\\/]node_modules[\\/]((?:@[^\\/]+[\\/])?[^\\/]+)/.exec(id)?.[1]?.replace("\\", "/");
}

/**
 * React, react-dom and scheduler go to the vendor chunk; the UI kit (Radix
 * primitives and their helpers, lucide-react, the class name helpers) to the
 * ui chunk. Project code loads in the entry and route groups. check-dist.mjs holds each
 * chunk to its own rules.
 */
function chunkOf(id: string): "vendor" | "ui" | "controls" | undefined {
  if (id.replace(/^\0/, "").startsWith("commonjsHelpers")) return "vendor";
  const file = id.replaceAll("\\", "/");
  // Overview metrics use the same clock as plan forms, so keep that hook
  // in the shell. These exact helpers are shared only between lazy routes.
  if (/\/src\/components\/(?:NamedRef|ResourceFields|CredentialFields|VerificationAction|ConditionsTable|ActionFields|ActionFactorField|PlanDialog)\.tsx$/.test(file) ||
      /\/src\/(?:api\/(?:names|changes|passkeys)|hooks\/(?:usePlanAction|useLiveApi)|lib\/(?:destination|secretVersion))\.ts$/.test(file) ||
      /\/src\/pages\/(?:sc02-projects\/dataService|sc03-app\/(?:versions|previewAccess))\.ts$/.test(file) ||
      /\/src\/pages\/sc03-app\/PreviewAccessActions\.tsx$/.test(file)) {
    return "controls";
  }
  const name = packageOf(id);
  if (name === undefined) return undefined;
  if (REACT.has(name)) return "vendor";
  if (UI.has(name)) return "ui";
  return undefined;
}

/**
 * Fails the production build when the module graph breaks a shipping rule:
 * a node_modules package outside scripts/runtime-packages.json, a module in
 * the wrong chunk, the development bearer session (ruling R-6 3) or the
 * development API mock (dev/mock).
 * check-dist.mjs then inspects the emitted files; this guard sees module ids,
 * which the files no longer carry.
 */
function bundleGuard(): Plugin {
  return {
    name: "codename-bundle-guard",
    apply: "build",
    generateBundle(_options, bundle) {
      // A CommonJS module shows up under several ids (proxy, exports); report it once.
      const failures = new Set<string>();
      for (const output of Object.values(bundle)) {
        if (output.type !== "chunk") continue;
        // A static dependency here would silently pull an editor or a whole
        // route group into the login screen. Check the actual Rollup graph.
        if (/^assets\/(index|shared|vendor|ui)-/.test(output.fileName)) {
          for (const dependency of output.imports) {
            if (!/^assets\/(index|shared|vendor|ui)-/.test(dependency)) {
              failures.add(`${output.fileName}: unexpected initial dependency ${dependency}`);
            }
          }
        }
        for (const [id, info] of Object.entries(output.modules)) {
          if (info.renderedLength === 0) continue;
          const path = id.replace(/^\0/, "").replace(/\?.*$/, "");
          const name = packageOf(path);
          const short = path.replace(/^.*[\\/](node_modules|src)[\\/]/, "$1/");
          if (name !== undefined && !REACT.has(name) && !UI.has(name) && !(FONTS.has(name) && path.endsWith(".css"))) {
            failures.add(`${output.fileName}: bundles ${short}`);
          }
          if (/[\\/]src[\\/]session[\\/]dev-bearer/.test(path)) {
            failures.add(`${output.fileName}: bundles the development bearer session`);
          }
          if (/[\\/]dev[\\/]mock[\\/]/.test(path)) {
            failures.add(`${output.fileName}: bundles the development API mock (dev/mock)`);
          }
          const expected = chunkOf(path);
          const projectChunk = ["index", "workloads", "activity", "settings"].includes(output.name) ||
            output.fileName.startsWith("assets/shared-");
          if (expected ? output.name !== expected : !projectChunk) {
            failures.add(`${output.fileName}: ${short} belongs in the ${expected ?? "application"} chunk`);
          }
        }
      }
      if (failures.size > 0) this.error(`bundle guard:\n${[...failures].join("\n")}`);
    },
  };
}

/** The license file of an installed package (LICENSE, LICENSE.md, license, LICENSE.txt, dist/LICENSE.txt). */
function licenseText(name: string): string {
  const root = fileURLToPath(new URL(`./node_modules/${name}/`, import.meta.url));
  for (const dir of ["", "dist/"]) {
    const file = readdirSync(`${root}${dir}`).find((f) => /^licen[cs]e(\.(md|txt))?$/i.test(f));
    if (file) return readFileSync(`${root}${dir}${file}`, "utf8").replace(/\r\n/g, "\n").trim();
  }
  throw new Error(`${name}: no license file to ship`);
}

/**
 * Build-time packages whose CSS (preflight, theme defaults, keyframes) is
 * copied into the stylesheet that ships.
 */
const STYLESHEET_SOURCES = ["tailwindcss", "tw-animate-css"];

/**
 * Emits assets/third-party-licenses-<hash>.txt: the license text of every
 * runtime package that ended up in the bundle, the bundled font and the
 * stylesheet sources. MIT, ISC, Apache-2.0 and OFL-1.1 all ask for their
 * notice to travel with the copies; minification drops most of the comments
 * that carried it.
 */
function licenseNotices(): Plugin {
  return {
    name: "codename-license-notices",
    apply: "build",
    generateBundle(_options, bundle) {
      const names = new Set<string>([...runtime.fonts, ...STYLESHEET_SOURCES]);
      for (const output of Object.values(bundle)) {
        if (output.type !== "chunk") continue;
        for (const [id, info] of Object.entries(output.modules)) {
          const name = info.renderedLength > 0 ? packageOf(id) : undefined;
          if (name !== undefined && (REACT.has(name) || UI.has(name))) names.add(name);
        }
      }
      const sections = [...names].sort().map((name) => {
        const manifest = JSON.parse(
          readFileSync(fileURLToPath(new URL(`./node_modules/${name}/package.json`, import.meta.url)), "utf8"),
        ) as { version: string; license: string };
        return `${"=".repeat(72)}\n${name} ${manifest.version} (${manifest.license})\n${"-".repeat(72)}\n${licenseText(name)}\n`;
      });
      this.emitFile({
        type: "asset",
        name: "third-party-licenses.txt",
        source: `Third-party software in the Codename web bundle.\nGenerated by web/vite.config.ts at build time; do not edit.\n\n${sections.join("\n")}`,
      });
    },
  };
}

/**
 * `npm run dev:mock` (vite --mode mock) answers /api/v1 from the in-memory
 * mock under dev/mock instead of proxying to a control plane (README: 개발용
 * 목 API). The mock is imported only here, only in that mode and only for
 * `vite serve`; a build never loads it.
 */
async function devMock(command: string, mode: string): Promise<PluginOption[]> {
  if (command !== "serve" || mode !== "mock") return [];
  const { codenameDevMock } = await import("./dev/mock/plugin");
  return [codenameDevMock()];
}

export default defineConfig(async ({ command, mode }): Promise<UserConfig> => ({
  base: "/",
  define: catalog,
  // shadcn/ui imports project files as @/…
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  // React's automatic JSX runtime through Vite's built-in esbuild transform;
  // no React plugin, so no Babel toolchain in devDependencies.
  esbuild: { jsx: "automatic", legalComments: "eof" },
  // Tailwind CSS v4 compiles src/styles/globals.css into the one hashed
  // stylesheet; lightningcss runs here at build time and never ships.
  plugins: [tailwindcss(), bundleGuard(), licenseNotices(), ...(await devMock(command, mode))],
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    // With the mock, /api never leaves the dev server.
    proxy: mode === "mock" ? {} : {
      "/api": {
        target,
        changeOrigin: true,
        xfwd: false,
        secure: true,
        configure: (proxy) => {
          proxy.on("proxyReq", (request) => {
            if (request.getHeader("origin")) request.setHeader("origin", new URL(target).origin);
          });
        },
      },
    },
  },
  preview: {
    host: "127.0.0.1",
    port: 4173,
    strictPort: true,
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    target: "es2022",
    sourcemap: false,
    // Fonts stay files under assets/ (font-src 'self'), never data: URLs.
    assetsInlineLimit: 0,
    // A <link rel="modulepreload"> would need the per-response CSP nonce too;
    // the entry script imports the other chunks itself under 'strict-dynamic'.
    modulePreload: false,
    cssCodeSplit: false,
    reportCompressedSize: false,
    rollupOptions: {
      // Radix and lucide mark their modules "use client" for React Server
      // Components; a client-only bundle ignores the directive by design.
      onwarn(warning, warn) {
        if (warning.code === "MODULE_LEVEL_DIRECTIVE" && warning.message.includes('"use client"')) return;
        warn(warning);
      },
      output: {
        chunkFileNames(chunk) {
          // Rollup otherwise names the shared shell after an arbitrary component.
          const named = chunk.isDynamicEntry || ["vendor", "ui", "controls"].includes(chunk.name);
          return named ? "assets/[name]-[hash].js" : "assets/shared-[hash].js";
        },
        onlyExplicitManualChunks: true,
        manualChunks: chunkOf,
      },
    },
  },
}));
