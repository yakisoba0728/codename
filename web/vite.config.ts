import { defineConfig, type Plugin } from "vite";

// The development server forwards REST calls to a running control plane so the
// browser talks to a single origin. CODENAME_API_ORIGIN must be the control
// plane's management origin: the API accepts only that Host and Origin
// (internal/cp/rest/middleware/origin.go), so the proxy presents both. The
// management CA is trusted through NODE_EXTRA_CA_CERTS (README).
const target = process.env.CODENAME_API_ORIGIN ?? "https://127.0.0.1:7400";

// The only packages allowed in the shipped bundle (ruling web-ui-v02, 2026-12-14
// supplement to R-5). Everything else in node_modules is build or test tooling.
const RUNTIME_PACKAGES = /[\\/]node_modules[\\/](react|react-dom|scheduler)[\\/]/;

/**
 * Fails the production build when the module graph breaks a shipping rule:
 * a node_modules package other than react, react-dom and scheduler, or the
 * development bearer session (ruling R-6 3). check-dist.mjs then inspects the
 * emitted files; this guard sees module ids, which the files no longer carry.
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
        for (const [id, info] of Object.entries(output.modules)) {
          if (info.renderedLength === 0) continue;
          const path = id.replace(/^\0/, "").replace(/\?.*$/, "");
          if (/[\\/]node_modules[\\/]/.test(path) && !RUNTIME_PACKAGES.test(path)) {
            failures.add(`${output.fileName}: bundles ${path.replace(/^.*[\\/]node_modules[\\/]/, "")}`);
          }
          if (/[\\/]src[\\/]session[\\/]dev-bearer/.test(path)) {
            failures.add(`${output.fileName}: bundles the development bearer session`);
          }
          const vendor = output.name === "vendor";
          if (vendor !== RUNTIME_PACKAGES.test(path) && !path.startsWith("commonjsHelpers")) {
            failures.add(`${output.fileName}: ${path.replace(/^.*[\\/](node_modules|src)[\\/]/, "$1/")} is in the wrong chunk`);
          }
        }
      }
      if (failures.size > 0) this.error(`bundle guard:\n${[...failures].join("\n")}`);
    },
  };
}

export default defineConfig({
  base: "/",
  // React's automatic JSX runtime through Vite's built-in esbuild transform;
  // no React plugin, so no Babel toolchain in devDependencies.
  esbuild: { jsx: "automatic", legalComments: "eof" },
  plugins: [bundleGuard()],
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    proxy: {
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
    assetsInlineLimit: 0,
    // A <link rel="modulepreload"> would need the per-response CSP nonce too;
    // the entry script imports the vendor chunk itself under 'strict-dynamic'.
    modulePreload: false,
    reportCompressedSize: false,
    rollupOptions: {
      output: {
        // React lives in its own chunk so check-dist can hold the application
        // chunk to stricter rules than the framework (see check-dist.mjs).
        manualChunks: (id) => (RUNTIME_PACKAGES.test(id) ? "vendor" : undefined),
      },
    },
  },
});
