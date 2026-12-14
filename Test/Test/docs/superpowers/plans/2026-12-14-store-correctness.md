# Store Correctness Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make cache tests describe the intended LRU-2 behavior and make cache access, node changes, and shutdown safe under concurrency.

**Architecture:** Keep the existing LRU and two-queue storage designs. Fix tests that contradict the documented L1-to-L2 promotion rule, then repair proven synchronization and lifecycle defects with focused regression tests. Run the full suite and Linux race detector in CI.

**Tech Stack:** Go 1.22+, standard library testing and synchronization, GitHub Actions.

**Spec:** `doc/lru-and-lru2-analysis.md` and `AGENTS.md`.

## Global Constraints

- Work on `fix/store-basics-and-races`; review before merging into `main`.
- Preserve LRU-2's rule: only a read hit in L1 promotes an entry to L2.
- Do not claim race safety until the race detector runs successfully.

## Review Focus

- A write that replaces an expired key must not be removed by an older asynchronous cleanup.
- Repeated `Close` must not panic or leave cleanup goroutines running.
- Concurrent node `Add`/`Remove`/`Get` must remain safe during shutdown.
- Per-bucket capacity assertions must derive from the configured hash distribution.
- The existing tests and the CI workflow must run from the nested Go module directory.

### Task 1: Align LRU-2 tests with promotion semantics

**Files:** `store/lru2_test.go`

- [x] Confirm the two baseline failures.
- [x] Replace automatic L1-to-L2 eviction expectation with an explicit cold-key eviction and read-hit promotion scenario.
- [x] Replace the arbitrary hit-rate interval with the exact capacity count for the deterministic key set.
- [x] Run `go test ./store -count=1` and commit.

### Task 2: Repair LRU cache access and shutdown

**Files:** `store/lru.go`, `store/lru_concurrency_test.go`

- [x] Add a failing test for repeated `Close` and a targeted expired-entry refresh regression.
- [x] Add a concurrent `GetWithExpiration` test intended for `go test -race`.
- [x] Use correct lock mode for recency updates and remove stale asynchronous deletion; make `Close` idempotent.
- [x] Run relevant tests and commit.

### Task 3: Stop background loops and validate node changes

**Files:** `store/lru2.go`, `store/lru2_test.go`, `consistenthash/con_hash.go`, `consistenthash/concurrency_test.go`, `peers.go`

- [x] Add failing lifecycle tests for LRU-2 and the consistent-hash balancer.
- [x] Add concurrent node-change and node-accounting tests; fix the observed lock gap.
- [x] Make background loops stoppable and close them from their owners; verify repeated close.
- [x] Run affected package tests and commit.

### Task 4: CI and final verification

**Files:** `.github/workflows/cache-tests.yml`, `Test/Test/doc/decisions.md` (paths from repository root)

- [x] Add Linux CI for `go test ./...` and `go test -race ./...` in `Test/Test`.
- [x] Run full local tests and inspect CI race results; fix newly observed failures.
- [x] Record behavior, test evidence, and remaining risks in the decision log.
- [x] Request independent code review and apply required fixes; merge after final verification.
