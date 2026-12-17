---
name: azursql-build-win
description: >-
  Use this skill when building, packaging, or verifying the Windows x64 Portable
  AzurSQL.exe binary from WSL2 with CGO_ENABLED=0.
---

# AzurSQL Windows x64 Cross-Build Runbook

## Prerequisites
- `go` (`1.23+`) and `pnpm` (or `npm`) installed in WSL2.
- `CGO_ENABLED=0` must be preserved (do not introduce CGO dependencies).

## Steps
1. Verify Go unit & race tests on Linux first:
   ```bash
   cd /home/v25050017/project/other/PL_SQL_Developer/AzurSQL
   go test -race -v ./internal/...
   ```
2. Type-check and bundle the Vue 3 + TypeScript frontend:
   ```bash
   cd /home/v25050017/project/other/PL_SQL_Developer/AzurSQL/frontend
   pnpm typecheck && pnpm build
   ```
3. Cross-compile `AzurSQL.exe` (Windows x64 GUI, zero CGO):
   ```bash
   cd /home/v25050017/project/other/PL_SQL_Developer/AzurSQL
   make build-win
   ```
4. Verify the output PE binary:
   ```bash
   file build/bin/AzurSQL.exe
   ls -lh build/bin/AzurSQL.exe
   ```
   Expected `file` output: `PE32+ executable (GUI) x86-64, for MS Windows`.

## Troubleshooting
- Do not run `wails build` without `-skipbindings` unless `libwebkit2gtk-4.0-dev` and `libgtk-3-dev` are installed on Ubuntu. `make build-win` calls `go build` directly with `-tags desktop,production -ldflags="-H windowsgui -s -w"` and embeds `frontend/dist`.
