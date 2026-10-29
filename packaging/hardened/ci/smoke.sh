#!/bin/bash
# smoke.sh DIST: install the freshly built tarball with the fork's install.sh on a
# systemd host (a CI runner), then check the hardening and sui-update end to end.
# DIST holds s-ui-linux-amd64.tar.gz. Must run as root, from the repository root.
# Destructive to the host's s-ui: never run it on a real node.
set -Eeuo pipefail

dist=$(realpath "${1:?dist directory}")
[ "$(id -u)" = 0 ] || { echo "run as root" >&2; exit 1; }
repo=$(pwd)
db=/usr/local/s-ui/db
port=2095
user=ci-admin
pass=ci-pass-$RANDOM$RANDOM

step() { echo; echo "=== $*"; }
die() { echo "smoke: FAIL: $*" >&2; journalctl -u s-ui --no-pager -n 50 >&2 || true; exit 1; }
as_sui() { runuser -u s-ui -- env SUI_DB_FOLDER=$db /usr/local/s-ui/sui "$@"; }
main_pid() { systemctl show -p MainPID --value s-ui; }
wait_healthy() {
    for _ in $(seq 30); do
        as_sui healthcheck >/dev/null 2>&1 && return 0
        sleep 1
    done
    die "panel did not come up"
}

step "install with install.sh from the local tarball"
(cd "$dist" && sha256sum s-ui-linux-amd64.tar.gz >SHA256SUMS)
echo n | SUI_LOCAL_DIR="$dist" bash "$repo/install.sh" ci
wait_healthy

step "runs as s-ui with only CAP_NET_BIND_SERVICE"
pid=$(main_pid)
[ "$(ps -o user= -p "$pid")" = s-ui ] || die "service user is $(ps -o user= -p "$pid")"
capeff=$(awk '/^CapEff/ { print $2 }' "/proc/$pid/status")
[ "$capeff" = 0000000000000400 ] || die "CapEff is $capeff"
[ "$(stat -c %U:%G:%a /usr/local/s-ui/sui)" = root:root:755 ] || die "binary is writable by the service"
[ -x /usr/local/sbin/sui-update ] || die "sui-update not installed"
[ -s /etc/s-ui/release-signers ] || die "release-signers not installed"

step "G1: backup download through the panel"
as_sui admin -username "$user" -password "$pass" >/dev/null
jar=$(mktemp)
base="http://127.0.0.1:$port/app"
curl -fsS -c "$jar" -H "Origin: http://127.0.0.1:$port" \
    --data-urlencode "user=$user" --data-urlencode "pass=$pass" "$base/api/login" | grep -q '"success":true' ||
    die "login failed"
curl -fsS -b "$jar" -o /tmp/smoke-backup.db "$base/api/getdb"
head -c 15 /tmp/smoke-backup.db | grep -q 'SQLite format 3' || die "backup download is not a database"

step "G3: a root CLI call does not break the service"
/usr/local/s-ui/sui setting -show >/dev/null
systemctl restart s-ui
wait_healthy
[ -z "$(find $db ! -user s-ui)" ] || die "files under $db not owned by s-ui after restart"

step "systemd-analyze security (informational)"
systemd-analyze security s-ui --no-pager | tail -n 1

step "sui-update: prepare signed releases with a throwaway key"
keys=$(mktemp -d)
ssh-keygen -q -t ed25519 -N '' -C ci -f "$keys/key"
echo "s-ui-hardened-release namespaces=\"s-ui-release\" $(cut -d' ' -f1,2 "$keys/key.pub")" >"$keys/signers"
conf=$(mktemp)
echo "SIGNERS=$keys/signers" >"$conf"
chmod 644 "$conf" "$keys/signers"
export SUI_UPDATE_CONF=$conf
sign() { (cd "$1" && sha256sum s-ui-linux-amd64.tar.gz >SHA256SUMS && ssh-keygen -q -Y sign -f "$keys/key" -n s-ui-release SHA256SUMS); }

good=$(mktemp -d)
cp "$dist/s-ui-linux-amd64.tar.gz" "$good/"
sign "$good"
ver=$(/usr/local/s-ui/sui -v | awk '/^S-UI Panel/ { print $NF }')
sum_before=$(sha256sum /usr/local/s-ui/sui | cut -d' ' -f1)

step "sui-update rejects a tampered SHA256SUMS"
bad=$(mktemp -d)
cp "$good"/* "$bad/"
echo "0000  extra" >>"$bad/SHA256SUMS"
if sui-update --from-dir "$bad" --force; then die "accepted a bad signature"; fi
[ "$(sha256sum /usr/local/s-ui/sui | cut -d' ' -f1)" = "$sum_before" ] || die "binary changed after a rejected update"

step "sui-update reinstalls a good release"
sui-update --from-dir "$good" --force --health-wait 20
wait_healthy

step "sui-update rolls back a release whose binary crashes"
broken=$(mktemp -d)
mkdir -p "$broken/x"
tar -xzf "$good/s-ui-linux-amd64.tar.gz" -C "$broken/x"
cat >"$broken/x/s-ui/sui" <<EOF
#!/bin/sh
case "\$1" in
-v) printf 'S-UI Panel\t %s\n' "9.9.9.9" ;;
migrate) exit 0 ;;
*) exit 1 ;;
esac
EOF
chmod 755 "$broken/x/s-ui/sui"
tar -C "$broken/x" -czf "$broken/s-ui-linux-amd64.tar.gz" s-ui
sign "$broken"
if sui-update --from-dir "$broken" --health-wait 20; then die "a crashing release was kept"; fi
wait_healthy
[ "$(/usr/local/s-ui/sui -v | awk '/^S-UI Panel/ { print $NF }')" = "$ver" ] || die "version not restored"
[ "$(stat -c %U /usr/local/s-ui/db/s-ui.db)" = s-ui ] || die "database owner not restored"

echo
echo "smoke: all checks passed"
