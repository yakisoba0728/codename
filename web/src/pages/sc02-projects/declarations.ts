import { assertResponse, validId } from "@/api/changes";
import type { ApiClient } from "@/api/client";
import type { Schemas } from "@/api/types";
import type { EnvPath } from "@/components/ResourceFields";
import { isResourceName } from "@/lib/cli";
import { publicKey, publicValue } from "../sc03-app/serviceSettings";

type Document = Schemas["Declaration"];
type Generations = Schemas["SpecPlan"]["baseGenerations"];
export type Declarations = {
  documents: Document[];
  requiredSecretKeys?: string[];
  baseGenerations?: Generations;
};
export const maxSpecBytes = 1 << 20;
const secretKey = /^[A-Z_][A-Z0-9_]{0,63}$/;
const kinds = new Set(["Application", "PlacementGroup", "Route", "VolumeClaim", "SecretRef", "PreviewGroup"]);
const object = (input: unknown): input is Record<string, unknown> =>
  typeof input === "object" && input !== null && !Array.isArray(input);

export function documentKey(doc: Document) {
  return doc.kind + "/" + (doc.kind === "SecretRef" ? doc.spec.key : doc.metadata.name);
}

// JSON.parse collapses repeated properties, which would let a reviewed file
// mean something different to another client. Scan only after syntax validation.
function distinctKeys(text: string) {
  const stack: Set<string>[] = [];
  for (const match of text.matchAll(/"(?:[^"\\]|\\.)*"|[{}[\]]/g)) {
    const token = match[0];
    if (token === "{" || token === "[") {
      if (stack.length >= 48) return false;
      stack.push(new Set());
    } else if (token === "}" || token === "]") {
      stack.pop();
    } else {
      let i = match.index + token.length;
      while (/\s/.test(text.charAt(i))) i++;
      if (text[i] !== ":") continue;
      const key: string = JSON.parse(token);
      const keys = stack.at(-1);
      if (!keys || keys.has(key) || key === "__proto__" || key === "constructor" || key === "prototype") return false;
      keys.add(key);
    }
  }
  return true;
}

function publicFields(map: unknown, references: boolean) {
  if (map === undefined) return true;
  return object(map) && Object.entries(map).every(([key, value]) => {
    if (references && object(value)) {
      return Object.keys(value).length === 1 && typeof value.secretRef === "string" && validId(value.secretRef);
    }
    return typeof value === "string" && publicValue(value) &&
      (publicKey(key) || (references && (key === "CODENAME_COMPOSE_PROJECT" || key === "CODENAME_POSTGRESQL_APPLICATION")));
  });
}

function validBuild(build: unknown) {
  return build === undefined || (object(build) && publicFields(build.args, false));
}

function safeDeclaration(input: unknown): input is Document {
  if (!object(input) || input.apiVersion !== "codename.example/v1alpha1" || typeof input.kind !== "string" ||
    !kinds.has(input.kind) || !object(input.metadata) || typeof input.metadata.name !== "string" ||
    !isResourceName(input.metadata.name) || !object(input.spec) ||
    Object.keys(input).some((key) => !["apiVersion", "kind", "metadata", "spec"].includes(key))) return false;
  const spec = input.spec;
  if (input.kind === "SecretRef") return Object.keys(spec).length === 1 && typeof spec.key === "string" && secretKey.test(spec.key);
  if (input.kind === "Application") {
    return validBuild(spec.build) && object(spec.services) && Object.values(spec.services).every((service) =>
      object(service) && publicFields(service.env, true) && validBuild(service.build));
  }
  return true;
}

export function matchingGenerations(generations: unknown, keys: string[]): generations is Generations {
  return object(generations) && Object.keys(generations).length === keys.length && keys.every((key) => {
    const n = generations[key];
    return Object.hasOwn(generations, key) && typeof n === "number" && Number.isSafeInteger(n) && n >= 0;
  });
}

export function bundleForImport(all: Document[], requiredSecretKeys: string[]): Schemas["Bundle"] {
  const documents = all.filter((doc) => doc.kind !== "PreviewGroup");
  const previewGroups = all.filter((doc) => doc.kind === "PreviewGroup");
  return { documents, requiredSecretKeys, ...(previewGroups.length ? { previewGroups } : {}) };
}

export function parseDeclarations(text: string): Declarations | undefined {
  if (!text || text.length > maxSpecBytes || new TextEncoder().encode(text).length > maxSpecBytes) return undefined;
  try {
    const value: unknown = JSON.parse(text, (_, v: unknown) => {
      if (typeof v === "number" && !Number.isSafeInteger(v)) throw new Error("Invalid integer");
      return v;
    });
    if (!object(value) || !distinctKeys(text) ||
      Object.keys(value).some((key) => !["documents", "previewGroups", "requiredSecretKeys", "baseGenerations"].includes(key))) return undefined;
    const { documents: primary, previewGroups, baseGenerations, requiredSecretKeys } = value;
    if (!Array.isArray(primary) || !primary.length || primary.length > 50 || !primary.every(safeDeclaration)) return undefined;
    if (requiredSecretKeys !== undefined && primary.some((doc) => doc.kind === "PreviewGroup")) return undefined;
    if (previewGroups !== undefined && (requiredSecretKeys === undefined || !Array.isArray(previewGroups) ||
      !previewGroups.length || primary.length + previewGroups.length > 50 ||
      !previewGroups.every((group) => safeDeclaration(group) && group.kind === "PreviewGroup"))) return undefined;
    const documents: Document[] = previewGroups ? [...primary, ...previewGroups] : primary;
    const keys = documents.map(documentKey);
    if (new Set(keys).size !== keys.length) return undefined;
    if (baseGenerations !== undefined && !matchingGenerations(baseGenerations, keys)) return undefined;
    if (requiredSecretKeys !== undefined && (!Array.isArray(requiredSecretKeys) || requiredSecretKeys.length > 100 ||
      !requiredSecretKeys.every((key) => typeof key === "string" && secretKey.test(key)))) return undefined;
    return { documents, baseGenerations, requiredSecretKeys };
  } catch {
    return undefined;
  }
}

export type Comparison =
  | { state: "invalid"; issues: Schemas["FieldIssue"][] }
  | { state: "stale" }
  | { state: "ready"; file: Declarations; difference: Schemas["SpecDifference"] };

export async function compareDeclarations(client: ApiClient, path: EnvPath, file: Declarations, signal: AbortSignal): Promise<Comparison> {
  const body = { documents: file.documents };
  const validation = await client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/validate",
    { path, body, signal });
  assertResponse(typeof validation.valid === "boolean" && Array.isArray(validation.errors));
  if (!validation.valid || validation.errors.length) return { state: "invalid", issues: validation.errors };
  signal.throwIfAborted();
  const difference = await client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/diff",
    { path, body, signal });
  const keys = file.documents.map(documentKey);
  const { baseGenerations, diff } = difference;
  assertResponse(matchingGenerations(baseGenerations, keys) && Array.isArray(diff) && diff.length <= keys.length &&
    new Set(diff.map((d) => d.path)).size === diff.length && diff.every((item) => {
      const key = item.path?.slice(1);
      return item.path?.startsWith("/") && keys.includes(key) &&
        item.change === (baseGenerations[key] === 0 ? "add" : "replace");
    }));
  if (file.baseGenerations && keys.some((key) => file.baseGenerations?.[key] !== baseGenerations[key])) return { state: "stale" };
  return { state: "ready", file, difference };
}
