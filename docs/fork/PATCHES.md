# Fork patch ledger

Every change this fork makes to upstream files. Before each upstream sync, check that every entry still applies. Once upstream merges an entry, delete it here.

Base: upstream tag `v1.6.6`. Branch: `hardened` (pushed as `main`). First release: `v1.6.6.1` (2026-10-30).

| ID | Upstream files | What and why | Status | Upstream PR |
| :--- | :--- | :--- | :--- | :--- |
| P1 | `service/upgrade.go` | `updateMethod()` returns `manual` when not running as root. An unprivileged process can neither replace its binary nor call `systemd-run`. | Waiting: the in-panel upgrade (#1298) is not in a release yet | — |
| P1b | `service/update.go`, `service/upgrade.go` | Release repo becomes an `-ldflags -X` variable, so the update check points at the fork. | Waiting: same reason as P1 | — |
| P2 | `database/backup.go`, `database/db.go`, `database/backup_test.go` | The backup scratch DB is created next to the open database, not next to the binary. Under `ProtectSystem=strict`, the binary's directory is read-only. | Done | Not yet |
| P3 | `service/setting.go`, `service/setting_test.go` | Saving `webCertFile`/`webKeyFile` (and the `sub*` pair) now loads the key pair as the running process first. Before this, a pair the service user could not read only failed at the next restart, and the panel did not come back. | Done | Not yet |
| P4 | `s-ui.service`, `install.sh`, `s-ui.sh` | The unit runs as user `s-ui` with only `CAP_NET_BIND_SERVICE` and a strict sandbox. Every CLI call goes through `sui_cli`, which uses `runuser`. Certificates live in `/etc/s-ui/cert`, and uninstall keeps them. Releases come from `SUI_REPO`. | Done (fork-specific) | Partly upstreamable |
| P8 | `install.sh`, `s-ui.sh` | `install.sh` installs `sui-update` to `/usr/local/sbin` and the release trust anchor to `/etc/s-ui/release-signers` (an existing one is kept). It also accepts `SUI_LOCAL_DIR` to install from local release files. The menu's update and custom-version entries call `sui-update` when it is installed. | Done (fork-specific) | No |
| P6 | `cmd/migration/main.go`, `cmd/migration/main_test.go` | `parseVersion` reads only the first three components, so the four-part fork version `1.6.6.1` compares as `1.6.6`. | Done | Low priority |
| P7 | `cmd/migration/main.go`, `cmd/migration/migrate_db_test.go` | Fixes a missing `version` row (left by a settings reset before 1.6.1). With that row gone, upstream replays the pre-1.2 migration, which drops inbounds, outbounds and endpoints and rebuilds them from a leftover `bin/config.json`. The fork now only replays it when those tables hold no data. | Done | Not yet |

Fork-only files (never conflict with upstream): `docs/fork/`, `packaging/hardened/`, `.github/workflows/fork-*.yml`, `.gitattributes`.

Upstream's `release.yml` and `docker.yml` are disabled in the repository's Actions settings, not deleted, so merges stay clean.

## Verification (2026-10-29)

- In a container on `golang:1.27-alpine` with CGO and the `test` build tags, `go test ./cmd/migration/ ./database/ ./service/` passes.
- P7's regression test fails when the guard is removed (checked by reverting the guard by hand).
- `bash -n install.sh s-ui.sh` passes.
- Fork CI on GitHub (2026-10-29): upstream tests, policy check, and the systemd smoke test (install, hardening, G1, G3, `sui-update` signature rejection, reinstall, rollback) all pass.

## Release v1.6.6.1 (2026-10-30)

Checked independently after publishing:

- `releases/latest` resolves to it; it is not a prerelease. Assets: amd64 and arm64 tarballs, `SHA256SUMS`, `SHA256SUMS.sig`.
- `ssh-keygen -Y verify` against `packaging/hardened/release-signers` passes (key `SHA256:rwx862LxpKpsS2HpRD/x9EH/i47hhTSPjcXXgAh4m2s`), and both tarballs match `SHA256SUMS`.
- The amd64 binary is a static x86-64 ELF with `1.6.6.1` embedded and sing-box v1.14.4. The scripts in the tarball have LF line endings.
- A SLSA v1 provenance attestation exists for the tarball, naming `fork-release.yml` at `refs/tags/v1.6.6.1`.
