---
name: azursql-oracle-smoke
description: >-
  Use this skill when running the Goal 1 live Oracle smoke-test CLI (cmd/oracle-smoke)
  against a local tnsnames.ora and credentials file without exposing passwords.
---

# AzurSQL Live Oracle Smoke-Test Runbook

## Security Rules
- NEVER print or echo the password or raw contents of `dbtest.txt`.
- Pass `-creds-file ./dbtest.txt` to `oracle-smoke` so credentials stay out of shell command arguments.

## Steps
1. Run from WSL2 (direct TCP test to the Oracle listener):
   ```bash
   cd /home/v25050017/project/other/PL_SQL_Developer/AzurSQL
   go run ./cmd/oracle-smoke -tns ./tnsnames.ora -creds-file ./dbtest.txt -timeout 15s
   ```
2. If WSL2 is network-isolated from the corporate VPN/subnet, cross-build the Windows smoke binary and run it directly from PowerShell on Windows:
   ```bash
   cd /home/v25050017/project/other/PL_SQL_Developer/AzurSQL
   make smoke-win
   ```
   Then run in Windows PowerShell from the copied folder:
   ```powershell
   .\oracle-smoke.exe -tns tnsnames.ora -creds-file dbtest.txt -timeout 15s
   ```
3. Verify all 6 checks report `PASS`:
   - `Connect & DUAL`, `UTF-8 Vietnamese`, `DBMS_OUTPUT`, `SYS_REFCURSOR`, `ROWID`, `Context Cancel`.

## Common Oracle Errors
- `ORA-28040` / `No matching authentication protocol`: Check `go-ora/v2` version and server `SQLNET.ALLOWED_LOGON_VERSION_SERVER`.
- `ORA-12514` / `ORA-12505`: Verify whether the `tnsnames.ora` entry uses `SERVICE_NAME` vs `SID`.
- `i/o timeout` in WSL2: Test from Windows host using `oracle-smoke.exe` when corporate VPN routes only Windows traffic.
