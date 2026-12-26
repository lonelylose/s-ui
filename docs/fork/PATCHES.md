# Fork patch ledger

Every change this fork makes to upstream files. Before each upstream sync, check that every entry still applies. Once upstream merges an entry, delete it here.

Base: upstream tag `v1.7.0` (merged 2026-12-26; before that `v1.6.10`, `v1.6.9`, `v1.6.8`, `v1.6.6`). Branch: `hardened` (pushed as `main`). First release: `v1.6.6.1` (2026-10-30).

| ID | Upstream files | What and why | Status | Upstream PR |
| :--- | :--- | :--- | :--- | :--- |
| P1 | `service/upgrade.go`, `service/fork_release_repo_test.go` | `updateMethod()` returns `manual` when not running as root. An unprivileged process can neither replace its binary nor call `systemd-run`, so the panel offers no in-place upgrade; `sui-update` stays the only update path. | Done (v1.6.8 merge) | Upstreamable |
| P1b | `service/update.go`, `service/upgrade.go`, `service/fork_release_repo_test.go` | `releaseRepo` is a link-time variable (`-X github.com/alireza0/s-ui/service.releaseRepo=...`); the release check and the download URL both follow it. `fork-ci.yml` and `fork-release.yml` set it to `${{ github.repository }}`. | Done (v1.6.8 merge) | Upstreamable |
| P2 | `database/backup.go`, `database/db.go`, `database/backup_test.go` | The backup scratch DB is created next to the open database, not next to the binary. Under `ProtectSystem=strict`, the binary's directory is read-only. | Done | Not yet |
| P3 | `service/setting.go`, `service/setting_test.go`, `service/setting_tls_pair_test.go` | Saving `webCertFile`/`webKeyFile` (and the `sub*` pair) now loads the key pair as the running process first. Before this, a pair the service user could not read only failed at the next restart, and the panel did not come back. Upstream 1.6.9 (#1363) adds the half-pair check after it; the two are complementary. Upstream's `TestSaveRejectsHalfTlsPair` saves placeholder files as a full pair, so the fork's copy uses `generateTestKeyPair`. | Done | Not yet |
| P4 | `s-ui.service`, `install.sh`, `s-ui.sh` | The unit runs as user `s-ui` with only `CAP_NET_BIND_SERVICE` and a strict sandbox. Every CLI call goes through `sui_cli`, which uses `runuser`. Certificates live in `/etc/s-ui/cert`, and uninstall keeps them. Releases come from `SUI_REPO`, including upstream's tag-pinned `latest_tag`/`run_installer`/`update_shell` (1.6.7) and `set_admin` (through `sui_cli`). | Done (fork-specific) | Partly upstreamable |
| P8 | `install.sh`, `s-ui.sh` | `install.sh` installs `sui-update` to `/usr/local/sbin` and the release trust anchor to `/etc/s-ui/release-signers` (an existing one is kept). It also accepts `SUI_LOCAL_DIR` to install from local release files; there a missing `SHA256SUMS` counts as "none published", while a download keeps upstream's fail-closed `fetch_sums` (only a 404 skips verification). The menu's update and custom-version entries call `sui-update` when it is installed, else upstream's `run_installer`. | Done (fork-specific) | No |
| P6 | `cmd/migration/main.go`, `cmd/migration/main_test.go` | `parseVersion` reads only the first three components, so the four-part fork version `1.6.6.1` compares as `1.6.6`. | Done | Low priority |
| P7 | `cmd/migration/main.go`, `cmd/migration/migrate_db_test.go` | Fixes a missing `version` row (left by a settings reset before 1.6.1). With that row gone, upstream replays the pre-1.2 migration, which drops inbounds, outbounds and endpoints and rebuilds them from a leftover `bin/config.json`. The fork now only replays it when those tables hold no data. | Done | Not yet |
| P9 | `util/subFetch.go`, `util/subToJson.go`, `sub/linkService.go`, `util/subFetch_test.go`, `sub/external_timeout_test.go` | External subscriptions of a client are fetched in parallel and share one 4 s wait; upstream (checked up to 1.7.0) fetches them one after the other with 10 s each, so a few dead sources outlast the client app's own timeout and it gets nothing. A source that times out or answers 5xx is replaced by its last good answer (in memory, up to 24 h), or left out. A 4xx empties the source. `fetch` goes through upstream's `getExternal`, which refuses non-public addresses; keep it that way. | Done | Upstreamable |

Fork-only files (never conflict with upstream): `docs/fork/`, `packaging/hardened/`, `.github/workflows/fork-*.yml`, `.gitattributes`, `service/fork_*_test.go`, `database/fork_*_test.go`.

Upstream's `release.yml` and `docker.yml` are disabled in the repository's Actions settings, not deleted, so merges stay clean. `fork-release.yml` copies some of `release.yml`'s build steps; when upstream changes them, port the change by hand (see the v1.6.9 sync).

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

## Upstream sync v1.6.6 -> v1.6.8 (2026-11-22)

Why the daily sync never produced a branch: it ran every day (GitHub starts the 03:17 UTC schedule hours late, around 10:00-12:00 UTC). It succeeded on 10-30 and 10-31, when there was nothing to merge. From 11-01 on, every run failed in "Needs a maintainer" with `Upstream v1.6.7 does not merge cleanly`, later `v1.6.8`: `install.sh` and `s-ui.sh` conflict with P4/P8. That failure is the designed signal (the run summary listed the files, and GitHub mails the failure); nobody acted on it. `SYNC_TOKEN` is set: without it the annotation would have named the token instead. The `upstream/*` tags only exist inside the runner (`git fetch` into that namespace, never pushed), so their absence on the remote is expected. The workflow now puts the conflicting files into the error annotation, which shows in the failure email and in the public API.

Merge, on branch `ci/sync-v1.6.8`:

- Conflicts only in `install.sh` (upstream's fail-closed `fetch_sums` against the fork's `SUI_LOCAL_DIR`) and `s-ui.sh` (upstream's tag-pinned installer, atomic `update_shell`, hidden-password `set_admin` against `SUI_REPO`, `sui-update` and `sui_cli`). Resolved as described in P4/P8; upstream's hard-coded `alireza0/s-ui` URLs in `s-ui.sh` now use `SUI_REPO`.
- P1/P1b are now implemented, because 1.6.7 ships the in-panel upgrade (#1298). `policy-check.sh` asserts both, and that both fork workflows set the `releaseRepo` ldflag.
- Database: no new migration step. 1.6.7 adds `inbounds.enable` (`default:true`) through `AutoMigrate` in `InitDB`; `cmd/migration/1_3.go` casts the BLOB column before `json_extract`. `database/fork_upgrade_test.go` takes a synthetic 1.6.6.1 database without the column through `MigrateDb` and `InitDB`: the inbound stays, comes out enabled, the client is kept, and the single version row moves to the running version. The offline rehearsal on node snapshots stays in the private repo.
- sing-box stays v1.14.4.

## Upstream sync v1.6.8 -> v1.6.9 (2026-12-03)

The daily sync merged v1.6.9 cleanly and opened PR #1 (`sync/v1.6.9`). Upstream changes: sing-box v1.14.6 and Go 1.27.4; dependency bumps for GO-2026-6888 and GO-2026-6865; sing-box now validates route rule actions when the core starts, and the panel refuses to drop or rename an outbound or endpoint that a route rule still references; quicgrace carries hysteria2 salamander/gecko and hysteria xplus obfuscation and realm hole punching through to the QUIC transport (#1372); Clash subscriptions keep every WebSocket header and treat a lowercase `host` as Host (#1368, #1370); naive client configs drop the TLS fields naive rejects (#1360); a database import must pass `PRAGMA quick_check` (#1358); saving a half-set TLS cert/key pair is rejected (#1363); `test.yml` passes `ldflags_for test` (`-checklinkname=0`) to `go test`.

- `test.yml` failed in `test` and `race` on exactly one test, `TestSaveRejectsHalfTlsPair`: `saving a full pair: unable to load webCertFile / webKeyFile: tls: failed to find any PEM data`. Upstream's test writes placeholder files and saves them as the legitimate full pair; P3 loads the pair at save time and rejects them. The linkname ldflags and sing-box 1.14.6 were not involved. The fork's copy of the test now uses `generateTestKeyPair` (see P3). Reproduced and checked with upstream's exact commands under go1.27.4 on linux/amd64 with cgo, as an unprivileged user: before the fix both jobs fail on that test only, after it both pass.
- `test.yml` is not redundant with Fork CI: on pull requests `fork-ci.yml` skips its `test` job, so `test.yml` is the only Go test gate on a sync PR. Keep it enabled.
- `fork-release.yml`: the cronet-go commit lookup now goes through the module proxy first, then the GitHub API with the job token, ported from upstream's `release.yml` (`8fa0562`). Unauthenticated, the API answers 403 once shared runner IPs use up their quota.
- Database: no new migration step and no model change. The only database change is the import `quick_check` in `validateImport`, which is independent of P2's scratch path.
- P2 (`database/backup.go`) and P3 (`service/setting.go`) still apply. Upstream's half-pair check runs after P3's load check, and they complement each other: P3 catches unreadable or invalid pairs, upstream's check catches half-set ones.

## Release v1.6.9.1 build failure (2026-12-04)

Tag `v1.6.9.1` was pushed twice. Both release runs failed in `build-amd64`, step `Build cronet toolchain env`, and nothing was published. cronet-go's `build-naive download-toolchain` runs naiveproxy's `get-openwrt.sh`, which pipes `curl https://downloads.openwrt.org/releases/23.05.5/...` straight into `tar` with no `-f` and no checksum. Since early December 2026 that host answers `503 Backend unavailable` for the end-of-life 23.05.5 tree (24.10.x is still served), so `xz` received an HTML error page. Upstream's own release keeps passing only because it restores the Chromium toolchain from `actions/cache`, which this fork deliberately does not use.

Fix in `fork-release.yml`, step `Pre-fetch OpenWrt musl toolchain (pinned)`:
- Download the toolchain from the official `archive.openwrt.org`.
- Verify it against a pinned sha256. The hash was cross-checked against archive.openwrt.org, mirror-03.infra.openwrt.org and a public mirror.
- Rewrite the script's `SDK_URL` to the local `file://` copy and add `-fsS` to its `curl`. Its extraction logic is unchanged.

This is stricter than upstream, which has no checksum. The pinned hashes, per matrix entry:
- amd64 (`x86/64`): `f1122c80…2c73`
- arm64 (`armsr/armv8`): `917bc1d5…14e9`

If cronet-go moves off OpenWrt 23.05.5, the `grep` guard in that step fails loudly; update the matrix then. `v1.6.9.1` is superseded by `v1.6.10.1` and was never published.

## Upstream sync v1.6.9 -> v1.6.10 (2026-12-06)

The daily sync merged v1.6.10 cleanly and opened PR #2 (`sync/v1.6.10`). Upstream changes:
- sing-box v1.14.7.
- Dependency bumps, including pion/dtls 3.1.13.
- Database restore: it now clears panel/sub cert/key settings this server cannot load, and stops on a failed restart. The panel then reports where it answers (#1374).
- `s-ui.sh`: start, stop and restart now poll the service for up to 10 s, and `stop` passes the service name to `check_status`.
- `network`: an IP literal is accepted as SNI, and bracketed IPv6 domains are matched.

- P2 still applies. `clearUnusableTLS` opens the uploaded temp DB, which is independent of P2's scratch path. For a fork node running as `s-ui`, it clears paths the service cannot read, such as `/root/...`, instead of locking the panel out.
- P4 and P8 (`s-ui.sh`): the merge keeps the fork's `svc_*` wrappers. Upstream's change only replaces the single 2 s status check with `wait_status`.
- Database: no new migration step.

## Upstream sync v1.6.10 -> v1.7.0 (2026-12-26)

Merged by hand on `ci/sync-v1.7.0`, covering v1.6.11 and v1.6.12 too. The daily sync did not run between 2026-12-06 and 2026-12-26 because GitHub had disabled workflows on this fork; the notice and the button to re-enable them are on the Actions page, while the API kept reporting `active`.

Conflicts:
- `s-ui.sh` (`set_setting`): upstream's argument array and new prompts, called through `sui_cli` (P4).
- `service/setting.go`: imports only. P3's load check and upstream's `SetWebCert` are separate paths.
- `sub/linkService.go`, `util/subToJson.go` (P9): upstream's limits on nesting, outbound count and node types are kept. `ParseExternalSub` takes the URL because upstream's new warnings log it.
- `go.mod`: upstream's versions. Go 1.27.5, sing-box v1.14.10.

What to check on a node before rolling out:
- Database: `to1_7_0` moves route rules, DNS servers and DNS rules out of the stored config into their own tables. An older binary does not read those tables, so going back needs the pre-update database. `sui-update` restores it when an update fails; a later manual downgrade has to do the same.
- Database: `to1_6_12` gives `api` services without a secret a random one, and deletes `ccm`/`ocm` services.
- External subscriptions whose host name resolves to a private, loopback or 100.64.0.0/10 address are now refused. An IP address written in the URL still works.
- `X-Forwarded-*` is believed from loopback only by default. A reverse proxy on another host must be added to `trustedProxies`.

The full Go tests pass on linux/amd64 with go1.27.5, also under the race detector with `-short`. A release build has not been run on this merge.

The first Fork CI run (51930686002) failed in the smoke test: `sui-update` stopped with exit code 141 after the signature check, before changing anything. Its `sui_version` let `awk` exit at the first match, so `sui -v` could die of SIGPIPE while still printing. The race is older than this sync and is also in the `sui-update` that v1.6.10.1 installed on nodes; if an update stops there with 141, run it again.
