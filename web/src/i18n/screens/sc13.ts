// Messages for SC-13 backups and restore (BackupsPage).
// Keys start with one of PREFIXES so screens never collide; messages.test.ts
// checks that. Add a key to `ko` first; TypeScript then requires it in `en`.
export const PREFIXES = ["backups."] as const;

const ko = {} as const;

const en: Record<keyof typeof ko, string> = {};

export const messages = { ko, en };
