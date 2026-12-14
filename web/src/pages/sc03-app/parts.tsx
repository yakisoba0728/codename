// Small presentational parts only SC-03 uses.
import { Ident } from "@/components/Ident";
import { UntrustedText } from "@/components/UntrustedText";
import { Dash } from "@/components/Values";

/** A revision by name when the list resolved it, else by UID. */
export function RevisionRef({ uid, names }: { uid: string | undefined; names: ReadonlyMap<string, string> }) {
  if (uid === undefined) return <Dash />;
  const name = names.get(uid);
  return name === undefined ? <Ident value={uid} /> : <UntrustedText text={name} source="revision" />;
}
