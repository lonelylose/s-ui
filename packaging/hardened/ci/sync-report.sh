#!/bin/bash
# sync-report.sh OLD NEW: markdown summary of an upstream release, focused on
# what the fork patches or has to re-check. OLD and NEW are upstream tag refs.
set -euo pipefail

old=${1:?old upstream ref}
new=${2:?new upstream ref}

# Files the fork changes, or whose changes need porting or a rehearsal.
watched=(
    .github/workflows/release.yml .github/workflows/docker.yml .github/workflows/test.yml
    Dockerfile Dockerfile.frontend-artifact entrypoint.sh build-tags.sh
    install.sh s-ui.sh s-ui.service
    service/update.go service/upgrade.go service/setting.go
    database/backup.go database/db.go
    cmd/migration go.mod
)

echo "## Upstream ${old#*/} -> ${new#*/}"
echo
echo "### Commits"
echo '```'
git log --no-merges --format='%h %s' "$old..$new" | head -n 100
echo '```'
echo
echo "### Files the fork patches or depends on"
changed=$(git diff --stat=120 "$old" "$new" -- "${watched[@]}")
if [ -n "$changed" ]; then
    echo '```'
    echo "$changed"
    echo '```'
else
    echo "None."
fi
echo
echo "### sing-box"
echo '```'
git diff "$old" "$new" -- go.mod | grep -E '^[-+]\s+github.com/sagernet/sing-box ' || echo "unchanged"
echo '```'
echo
added=$(git diff --name-status "$old" "$new" -- cmd/migration | awk '$1 == "A" { print $2 }')
if [ -n "$added" ]; then
    echo "### New migration files: rehearse every node before rollout"
    echo '```'
    echo "$added"
    echo '```'
    echo
fi
echo "### Checklist"
echo "- [ ] release.yml changes ported to fork-release.yml where they matter"
echo "- [ ] PATCHES.md still accurate; drop patches upstream has merged"
echo "- [ ] Fork CI green (policy check, smoke test)"
