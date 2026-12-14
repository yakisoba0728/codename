// Package compose normalizes and validates the image-based, single-host Docker
// Compose subset that a NativeStack (spec.format: compose) may carry.
//
// It is a pure library: Parse reads one file, interpolates it with explicit
// inputs only, and maps the allowlisted keys to a typed Project; ReadEnvFile
// and CheckFiles read referenced files through a root-bound fs.FS. Every
// rejection is a Problem with a JSON pointer and a stable Rule, never a value.
//
// Design sources:
//   - F-CMP-001 allowlist and rejections, F-CMP-002 routing labels,
//     F-CMP-003 interpolation sources and redaction, F-CMP-010 file boundary
//     (docs/design/01-prd.md §8.11)
//   - D-025, D-062 (docs/design/00-decisions.md)
//   - 07-migration-templates.md §3.2–§3.3
//   - SEC-REQ-007, SEC-REQ-008, SEC-REQ-016 (docs/design/03-security.md)
//   - choices the design leaves open: docs/design/rulings/compose-validation.md
package compose
