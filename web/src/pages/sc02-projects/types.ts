// Schema types used only by SC-02. src/api/types.ts has no short names for
// them yet, so they are named here instead of editing the shared file.
import type { Schemas } from "../../api/types";

export type Project = Schemas["Project"];
export type Environment = Schemas["Environment"];
export type Application = Schemas["Application"];
export type Release = Schemas["Release"];
