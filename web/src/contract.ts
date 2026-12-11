// Compile-time contract check (docs/17-architecture-v2.md, ADR-007). The controller's
// REST API is specified in api/openapi/controller.v1.yaml; src/generated/controller-api.ts
// is generated from it (`npm run gen:api`). The UI keeps its own, friendlier types in
// types.ts; this file makes `npm run typecheck` fail if they drift from the contract:
//   - everything the controller sends must fit the type the UI reads it as;
//   - everything the UI sends must fit what the controller accepts.
import type { components } from "./generated/controller-api";
import type {
  ApiErrorBody,
  ExportPayload,
  ReduceResult,
  Run,
  RunEvent,
  Scenario,
} from "./types";

type Schemas = components["schemas"];

// `true` only if From is assignable to To; otherwise `never`, and assigning `true`
// to it is a compile error.
type Fits<From, To> = [From] extends [To] ? true : never;

// Controller -> UI.
const run: Fits<Schemas["Run"], Run> = true;
const event: Fits<Schemas["Event"], RunEvent> = true;
const reduction: Fits<Schemas["Reduction"], ReduceResult> = true;
const exported: Fits<{ schema_version: 1; run: Schemas["Run"]; events: Schemas["Event"][] }, ExportPayload> = true;
const error: Fits<Schemas["ErrorBody"], ApiErrorBody> = true;
const envMismatch: Fits<Schemas["EnvironmentMismatchBody"], ApiErrorBody> = true;
// UI -> controller.
const scenario: Fits<Scenario, Schemas["Scenario"]> = true;

export const contractChecks = { run, event, reduction, exported, error, envMismatch, scenario } as const;
