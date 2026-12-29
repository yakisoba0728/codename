import { validId } from "@/api/changes";
import type { EnvPath } from "@/components/ResourceFields";
import { isResourceName } from "@/lib/cli";

export type TemplateKey = "postgresql" | "uptime-kuma" | "umami";
export type Template = {
  name: TemplateKey;
  title: string;
  version: string;
  digest: string;
  minimum: { cpus: number; memoryBytes: number; volumeBytes: number };
};

declare const __CODENAME_TEMPLATES__: { issuedAt: string; expiresAt: string; entries: Template[] };
export const templateCatalog = __CODENAME_TEMPLATES__;
export const currentCatalog = (now: number) =>
  Date.parse(templateCatalog.issuedAt) <= now && now < Date.parse(templateCatalog.expiresAt);

export type TemplateResources =
  | { template: "postgresql"; volume: string; password: string }
  | { template: "uptime-kuma"; volume: string }
  | { template: "umami"; database: string; secret: string };

function resourceFlags(input: TemplateResources) {
  switch (input.template) {
    case "postgresql":
      if (!validId(input.volume) || !validId(input.password)) return;
      return `--volume-claim-id ${input.volume} --password-secret-id ${input.password}`;
    case "uptime-kuma":
      if (!validId(input.volume)) return;
      return `--volume-claim-id ${input.volume}`;
    case "umami":
      if (!validId(input.database) || !validId(input.secret) || input.database === input.secret) return;
      return `--database-url-secret-id ${input.database} --app-secret-id ${input.secret}`;
  }
}

export function templateCommands(path: EnvPath, group: string, server: string, name: string, input: TemplateResources, now: number) {
  if (!currentCatalog(now) || !validId(path.orgId) || !validId(path.projectId) || !validId(path.environmentId) ||
    !validId(group) || !validId(server) || !isResourceName(name) || (input.template === "postgresql" && name.length > 52)) return;
  const template = templateCatalog.entries.find((item) => item.name === input.template);
  const flags = resourceFlags(input);
  if (!template || !flags || !/^sha256:(?!0{64}$)[0-9a-f]{64}$/.test(template.digest)) return;
  const pinned = `${name} --template ${template.name} --template-version ${template.version} --template-digest ${template.digest}`;
  const args = `${pinned} --accept-development --group-id ${group} --server-id ${server} ${flags}`;
  const scope = `--org-id ${path.orgId} --project-id ${path.projectId} --environment-id ${path.environmentId}`;
  const file = `codename-${name}-target.json`;
  const target = `${args} --target-file ${file} ${scope}`;
  return {
    report: `(set -C && codename-agent template-target --state-dir "\${NODE:?}" > ${file})`,
    plan: `codename template plan ${target}`,
    apply: `codename template apply ${target}` + ' --plan-digest "${PLAN_DIGEST:?}" --idempotency-key "${REQUEST_KEY:?}"',
    render: `codename template render ${args} --spec-file codename-${name}.json`,
    file,
  };
}
