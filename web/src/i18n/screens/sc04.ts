// Messages for SC-04 servers and clusters (ServersPage, ServerPage, ClusterPage).
// Keys start with one of PREFIXES so screens never collide; messages.test.ts
// checks that. Add a key to `ko` first; TypeScript then requires it in `en`.
export const PREFIXES = ["servers.", "server.", "cluster."] as const;

const ko = {} as const;

const en: Record<keyof typeof ko, string> = {};

export const messages = { ko, en };
