#!/bin/bash
# package.sh BINARY PLATFORM OUTDIR
#
# Lays out the release tarball install.sh and sui-update expect:
#   s-ui/{sui, s-ui.sh, s-ui.service, sui-update, release-signers, profiles/}
# and writes OUTDIR/s-ui-linux-PLATFORM.tar.gz. Run from the repository root.
set -euo pipefail

bin=${1:?binary}
platform=${2:?platform}
out=${3:?output directory}

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
mkdir -p "$stage/s-ui" "$out"

install -m 755 "$bin" "$stage/s-ui/sui"
install -m 755 s-ui.sh "$stage/s-ui/s-ui.sh"
install -m 644 s-ui.service "$stage/s-ui/s-ui.service"
install -m 755 packaging/hardened/sui-update "$stage/s-ui/sui-update"
install -m 644 packaging/hardened/release-signers "$stage/s-ui/release-signers"
cp -r packaging/hardened/profiles "$stage/s-ui/profiles"
chmod 644 "$stage/s-ui/profiles/"*

# Fixed owner and mtime, so the same inputs give the same tarball.
tar --sort=name --owner=0 --group=0 --numeric-owner \
    --mtime="@${SOURCE_DATE_EPOCH:-0}" \
    -C "$stage" -czf "$out/s-ui-linux-$platform.tar.gz" s-ui
echo "packaged $out/s-ui-linux-$platform.tar.gz"
