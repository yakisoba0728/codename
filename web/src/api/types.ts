// Short names for the generated OpenAPI types. Import schema types from here,
// never from schema.d.ts directly, so a regenerated file changes one import.
import type { components, paths } from "./schema";

export type { paths };
export type Schemas = components["schemas"];

export type Problem = Schemas["Problem"];
export type StreamRecord = Schemas["StreamRecord"];
export type LogRecord = Schemas["LogRecord"];
export type StreamEnd = Schemas["StreamEnd"];

export type AccessStatus = Schemas["AccessStatus"];
export type SessionStatus = Schemas["SessionStatus"];
export type SessionIssued = Schemas["SessionIssued"];
export type MFAInput = Schemas["MFAInput"];
export type Organization = Schemas["Organization"];
export type Server = Schemas["Server"];
export type Cluster = Schemas["Cluster"];
export type CommonPhase = Schemas["CommonPhase"];
export type Condition = Schemas["Condition"];
export type UntrustedBlock = Schemas["UntrustedBlock"];
export type Capability = Schemas["Capability"];

export type Project = Schemas["Project"];
export type Environment = Schemas["Environment"];
export type Application = Schemas["Application"];
export type Placement = Schemas["Placement"];
export type ServiceObservation = Schemas["ServiceObservation"];
export type Revision = Schemas["Revision"];
export type Release = Schemas["Release"];
export type Assignment = Schemas["Assignment"];
export type Target = Schemas["Target"];
export type Route = Schemas["Route"];

export type Operation = Schemas["Operation"];
export type OperationPhase = Schemas["OperationPhase"];
export type ProgressRecord = Schemas["ProgressRecord"];
export type GapRecord = Schemas["GapRecord"];
export type ChangePlan = Schemas["ChangePlan"];

/** Every list response has this shape (OrganizationPage, ServerPage, ...). */
export interface Page<T> {
  items: T[];
  nextPageToken?: string;
}
