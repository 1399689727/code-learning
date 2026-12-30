# internal/app Cleanup Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Reduce application-layer duplication and make Analyze stages easier to navigate while making project-guide lookup follow the established ID-first project selector rule.

**Architecture:** T025 is a behavior-preserving file and interface cleanup within existing packages. T026 extracts bare registered-project matching into `projectselection` and reuses it from `MaterialReader`; project-guide lookup remains database-backed and does not validate or read project files. The current CLI does not register a separate `guide` command.

**Tech Stack:** Go 1.21, standard library, existing application packages and tests.

**Spec:** [`Documents/SDD/architecture.md`](../../../Documents/SDD/architecture.md), [`Documents/SDD/specs/detail.md`](../../../Documents/SDD/specs/detail.md), [`Documents/SDD/specs/system-baseline.md`](../../../Documents/SDD/specs/system-baseline.md)

## Approaches

1. Delete code based on names or apparent age. Rejected because there is no evidence that the application migrations or safeguards are dead, and deleting by appearance risks data or recovery behavior.
2. Split code by responsibility, preserve behavior, and make selector policy shared. Selected because the analysis found clear duplicate interface/context mechanisms plus one concrete selector inconsistency.
3. Reorganize all application packages and introduce new layers. Rejected because existing package boundaries already match use cases and the main problems are local to Analyze and project selection.

## Global Constraints

- Keep compatibility at Go 1.21, as declared in `go.mod`.
- Do not change Learn, Analyze, clean, or fix user-visible behavior in T025.
- `MaterialReader.LoadProjectGuide` reads SQLite snapshots only; it must not read target-project files.
- For bare project selectors, exact ID takes precedence over exact project name; duplicate exact names are ambiguous.
- Do not alter SQLite schema or data.

## Review Focus

- Analyze full, SDD-only, and comment-only modes retain their stage names in attempt records; cover explicitly with a mode-to-attempt regression test.
- Comment retries, cancellation, concurrency, checkpoints, and source hash checks retain their behavior; run existing Analyze tests after moving code.
- A project ID that equals another project's name resolves to the ID match in project-guide lookup; add a regression test before changing selection code.
- Duplicate project names remain ambiguous; cover the shared selector helper.
- `MaterialReader.LoadProjectGuide` uses SQLite snapshots without a target-project directory; cover with an in-memory reader stub.

---

### Task 1: T025 Application-layer responsibility cleanup

**Files:**
- Modify: `internal/app/analyze/analyze.go`
- Create: `internal/app/analyze/sdd.go`
- Create: `internal/app/analyze/comment.go`
- Modify: `internal/app/analyze/analyze_test.go`
- Create: `internal/app/analyze/analyze_sdd_test.go`
- Create: `internal/app/analyze/analyze_comment_test.go`
- Modify: `internal/app/ports/ports.go`
- Modify: `internal/app/learn/learn.go`
- Modify: `internal/app/learn/learning_graph_test.go`
- Modify: `internal/app/project_guide.go`
- Modify: `internal/app/coderepair/code_repair.go`
- Modify: `Documents/SDD/project-layout.md`

**Interfaces:**
- Keep public `analyze.Service`, `Stage`, `Result`, and `RunMode` signatures unchanged.
- Pass `mode Stage` explicitly to internal `runSDD` and `runComment` helpers; remove `runModeContextKey` and `serviceMode`.
- Use `projectselection.Paths` for `Learner.Paths`; remove the duplicate `ports.ProjectPathResolver` declaration.

- [x] Record a passing baseline with `go test ./internal/app/...` and `go vet ./internal/app/...` before moving files.
- [x] Move SDD generation helpers from `analyze.go` into `sdd.go`; keep function bodies and persistence ordering unchanged.
- [x] Move comment generation, worker scheduling, and `annotationResult` into `comment.go`; keep checkpoint and source-write ordering unchanged.
- [x] Pass the requested `Stage` directly into the stage helpers and remove context-based mode storage.
- [x] Move SDD and comment tests from `analyze_test.go` into the two stage-focused test files; keep shared fakes and fixtures in `analyze_test.go` and do not change assertions.
- [x] Replace `ports.ProjectPathResolver` with `projectselection.Paths` in Learn and its test stub.
- [x] Remove duplicated adjacent function-comment sentences in `project_guide.go` and `code_repair.go` while preserving their distinct guarantees.
- [x] Update `project-layout.md` with the new Analyze source and test file responsibilities.
- [x] Run `gofmt`, `go test ./internal/app/...`, `go vet ./internal/app/...`, and `git diff --check`; compare behavior-sensitive test coverage to the baseline.

### Task 2: T026 Share ID-first registered project matching with guide

**Files:**
- Modify: `Documents/SDD/specs/detail.md`
- Modify: `internal/app/projectselection/selector.go`
- Modify: `internal/app/projectselection/selector_test.go`
- Modify: `internal/app/material_reader.go`
- Create: `internal/app/material_reader_test.go`

**Interfaces:**
- Add `projectselection.FindRegistered(selector string, projects []model.Project) (model.Project, error)` for bare registered names and IDs.
- Keep `Resolve` responsible for absolute-path validation and registered-path validation; reuse `FindRegistered` only for bare selectors.
- `MaterialReader.LoadProjectGuide` uses `FindRegistered` and continues to compose content from SQLite records and snapshots.

- [x] Update `detail.md` to state that application project-guide lookup resolves exact ID first, then unique exact name, with duplicate names rejected; clarify that the current CLI has no separate `guide` command.
- [x] Add a failing `MaterialReader.LoadProjectGuide` test where one project's ID equals another project's name; expect the ID-matched project and its topics.
- [x] Add or extend selector tests for exact ID precedence, unique names, duplicate names, and unknown selectors through `FindRegistered`.
- [x] Run the focused new tests and confirm the ID/name collision test fails against the current implementation.
- [x] Implement `FindRegistered` and reuse it from `Resolve` and `MaterialReader.LoadProjectGuide` without adding filesystem access to `guide`.
- [x] Run `gofmt`, `go test ./internal/app/...`, `go vet ./internal/app/...`, and `git diff --check`.

### Review follow-up

- [x] Correct the project-guide documentation and task wording so they describe the existing application API rather than an unregistered CLI command.
- [x] Add explicit assertions for the `full → codegraphy/sdd/comment`, `sdd → codegraphy/sdd`, and `comment → comment` attempt combinations.
- [x] Correct the Analyze artifact helper comment and the project-layout test-file mapping found during final review.
