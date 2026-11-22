#!/bin/bash
# policy-check.sh: static checks that the fork's hardening has not been lost,
# typically in an upstream merge. Run from the repository root.
set -uo pipefail

fail=0
bad() {
    echo "policy: $*" >&2
    fail=1
}
need() { # need FILE REGEX WHY
    grep -Eq -- "$2" "$1" || bad "$1 lacks '$2' ($3)"
}

unit=s-ui.service
need $unit '^User=s-ui$' "the service runs unprivileged"
need $unit '^ProtectSystem=strict$' "read-only system"
need $unit '^NoNewPrivileges=true$' "no privilege regain"
need $unit '^CapabilityBoundingSet=CAP_NET_BIND_SERVICE$' "default capability profile"
need $unit '^ReadWritePaths=/usr/local/s-ui/db$' "only the database is writable"
need $unit '^WorkingDirectory=/usr/local/s-ui/db$' "G2: relative sing-box paths"
need $unit '^ExecStartPre=\+/bin/chown -hR s-ui:s-ui /usr/local/s-ui/db$' "G3: ownership self-heal"

for f in install.sh s-ui.sh; do
    grep -n '/root/cert' "$f" && bad "$f writes certificates under /root again"
done
need install.sh '^SUI_REPO="\$\{SUI_REPO:-lonelylose/s-ui\}"' "installs come from the fork"
need s-ui.sh '^SUI_REPO="\$\{SUI_REPO:-lonelylose/s-ui\}"' "menu points at the fork"
need install.sh 'sui_cli migrate' "CLI runs as the service user"

need cmd/migration/main_test.go '1\.6\.6\.1' "P6: four-part version tests"
need cmd/migration/migrate_db_test.go 'TestMigrateDbMissingVersionKeepsTables' "P7 regression test"
need database/backup.go 'os\.CreateTemp\(dbDir' "P2: backup scratch file next to the database"
need service/upgrade.go 'os\.Geteuid\(\) != 0' "P1: no in-panel upgrade when unprivileged"
need service/update.go '^var releaseRepo = ' "P1b: release repository is a link-time variable"
for wf in .github/workflows/fork-ci.yml .github/workflows/fork-release.yml; do
    need "$wf" 'service\.releaseRepo=\$\{\{ github\.repository \}\}' "P1b: the build points the update check at the fork"
done

need packaging/hardened/release-signers '^s-ui-hardened-release namespaces="s-ui-release" ssh-ed25519 ' "release trust anchor"

for wf in .github/workflows/fork-*.yml; do
    # Every third-party action pinned to a full commit SHA.
    grep -nE '^\s*(-\s*)?uses:' "$wf" | grep -vE 'uses:\s*\./' | grep -vE '@[0-9a-f]{40}(\s|$)' &&
        bad "$wf has an action not pinned to a commit SHA"
    grep -n 'releases/latest' "$wf" && bad "$wf downloads an unpinned 'latest' artifact"
done
grep -ln 'pull_request_target' .github/workflows/*.yml && bad "pull_request_target hands secrets to fork PRs"

if [ $fail = 0 ]; then
    echo "policy: all checks passed"
fi
exit $fail
