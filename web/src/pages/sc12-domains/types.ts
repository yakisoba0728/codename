// Schema types SC-12 needs that src/api/types.ts does not export yet. src/api is
// outside this screen's files; move these there when the screens are merged.
import type { Schemas } from "../../api/types";

export type Tunnel = Schemas["Tunnel"];
export type ProviderAccount = Schemas["ProviderAccount"];
