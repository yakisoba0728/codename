// Messages for SC-12 domains and tunnels (DomainsPage, TunnelsPage, TunnelPage).
// Keys start with one of PREFIXES so screens never collide; messages.test.ts
// checks that. Add a key to `ko` first; TypeScript then requires it in `en`.
export const PREFIXES = ["domains.", "tunnels.", "tunnel."] as const;

const ko = {} as const;

const en: Record<keyof typeof ko, string> = {};

export const messages = { ko, en };
