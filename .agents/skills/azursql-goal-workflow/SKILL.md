---
name: azursql-goal-workflow
description: >-
  Use this skill when starting or executing any Goal or Milestone from PLAN.md
  for the AzurSQL project, ensuring adherence to AGENTS.md and DESIGN.md.
---

# AzurSQL Goal Execution Workflow

## Steps
1. Read `PLAN.md`, `AGENTS.md`, and `DESIGN.md` in `/home/v25050017/project/other/PL_SQL_Developer/AzurSQL/`.
2. Identify the target Goal and its Milestones/Phases (`- [ ]`) in `PLAN.md`.
3. Implement backend changes strictly under `internal/` (keeping Zero-CGO and Wails-free `internal/` packages) and expose typed methods in `internal/app/`.
4. Implement frontend changes strictly following `DESIGN.md` tokens, compact density, and `frontend/src/api/azursql.ts` bindings.
5. Run verification gates:
   - `go test -race -v ./internal/...`
   - `cd frontend && pnpm typecheck && pnpm build`
   - `make build-win`
6. Check off completed Phases/Milestones (`- [x]`) and update the Goal Tracker table in `PLAN.md`.
