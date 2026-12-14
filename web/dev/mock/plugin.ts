// Vite dev-server plugin that answers /api/v1/* and /__mock/* from the
// in-memory mock (api.ts) instead of proxying to a control plane. Only
// `npm run dev:mock` (vite --mode mock) loads it, and only for `vite serve`:
// it never takes part in a build, and nothing under dev/ ships (bundle guard
// in vite.config.ts, scripts/check-dist.mjs).
import type { IncomingMessage, ServerResponse } from "node:http";
import type { Plugin } from "vite";
import { createMockApi, mockedOperations } from "./api";
import { applyScenario, DEFAULT_SCENARIO } from "./scenario";

const MAX_BODY = 64 * 1024;

function readBody(req: IncomingMessage): Promise<string | undefined> {
  if (req.method === "GET" || req.method === "HEAD") return Promise.resolve(undefined);
  return new Promise((resolve, reject) => {
    let size = 0;
    const chunks: Buffer[] = [];
    req.on("data", (chunk: Buffer) => {
      size += chunk.length;
      if (size > MAX_BODY) {
        reject(new Error("request body too large"));
        req.destroy();
        return;
      }
      chunks.push(chunk);
    });
    req.on("end", () => resolve(chunks.length ? Buffer.concat(chunks).toString("utf8") : undefined));
    req.on("error", reject);
  });
}

export function codenameDevMock(): Plugin {
  return {
    name: "codename-dev-mock",
    apply: "serve",
    configureServer(server) {
      const scenario = applyScenario(DEFAULT_SCENARIO, process.env.CODENAME_MOCK_SCENARIO ?? "");
      const api = createMockApi({ scenario });
      const logger = server.config.logger;
      logger.info(
        `\n  codename dev mock: /api/v1 is answered from web/dev/mock (${mockedOperations().length} operations, no control plane).\n` +
          `  scenario: /__mock/scenario   start value: ${process.env.CODENAME_MOCK_SCENARIO || "(defaults)"}\n`,
      );

      server.middlewares.use((req: IncomingMessage, res: ServerResponse, next: (error?: unknown) => void) => {
        const url = req.url ?? "/";
        if (!url.startsWith("/api/") && !url.startsWith("/__mock/")) return next();
        const controller = new AbortController();
        res.on("close", () => {
          if (!res.writableFinished) controller.abort();
        });
        const started = Date.now();
        void (async () => {
          const headers: Record<string, string | undefined> = {};
          for (const [name, value] of Object.entries(req.headers)) headers[name] = Array.isArray(value) ? value.join(", ") : value;
          const body = await readBody(req);
          const reply = await api.handle({ method: req.method ?? "GET", url, headers, body, signal: controller.signal });
          res.writeHead(reply.status, reply.headers);
          if (reply.body === null) res.end();
          else if (typeof reply.body === "string") res.end(reply.body);
          else {
            for await (const line of reply.body) {
              if (controller.signal.aborted) break;
              res.write(line);
            }
            res.end();
          }
          if (url.startsWith("/api/")) {
            logger.info(`[mock] ${req.method} ${url.split("?")[0]} ${reply.status} ${Date.now() - started}ms`, { timestamp: true });
          }
        })().catch((error: unknown) => {
          if (controller.signal.aborted) return;
          logger.error(`[mock] ${req.method} ${url}: ${String(error)}`);
          if (!res.headersSent) res.writeHead(500, { "content-type": "text/plain" });
          res.end();
        });
      });
    },
  };
}
