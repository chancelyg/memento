#!/usr/bin/env bash
# Install the latest Memento release and roll back if it does not come up.
#
# Run as root, normally from memento-update.timer. Settings can be overridden
# in the environment (the unit reads /etc/default/memento-update).
# Prereleases are never installed.
set -euo pipefail

REPO=${REPO:-chancelyg/memento}
BIN=${BIN:-/usr/local/bin/memento}
DATA=${DATA:-/var/lib/memento}
SERVICE=${SERVICE:-memento}
HEALTH=${HEALTH:-http://127.0.0.1:23457/api/health}
BACKUPS=${BACKUPS:-/var/backups/memento}
KEEP=${KEEP:-3}

log() { echo "memento-update: $*"; }

exec 9>/run/memento-update.lock
flock -n 9 || { log "another update is running"; exit 0; }

case "$(uname -m)" in
x86_64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) log "unsupported architecture $(uname -m)"; exit 1 ;;
esac

# The latest release page redirects to /releases/tag/<tag>.
url=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest")
latest=${url##*/}
[[ $latest =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { log "unexpected latest release: $latest"; exit 1; }
[[ -x $BIN ]] || { log "$BIN not found; install Memento first"; exit 1; }
# Builds before v2.0.0 have no version command.
current=$("$BIN" version 2>/dev/null || echo unknown)
if [[ $current == "$latest" ]]; then
	exit 0
fi
log "updating $current -> $latest"

work=$(mktemp -d)
# Whatever fails below, never leave the site stopped.
trap 'rm -rf "$work"; systemctl is-active -q "$SERVICE" || systemctl start "$SERVICE"' EXIT
base="https://github.com/$REPO/releases/download/$latest"
curl -fsSL -o "$work/memento-linux-$arch" "$base/memento-linux-$arch"
curl -fsSL -o "$work/SHA256SUMS" "$base/SHA256SUMS"
(cd "$work" && grep " memento-linux-$arch\$" SHA256SUMS | sha256sum -c --quiet -)
chmod 0755 "$work/memento-linux-$arch"
[[ $("$work/memento-linux-$arch" version) == "$latest" ]] || { log "downloaded binary reports another version"; exit 1; }

healthy() {
	for _ in $(seq 30); do
		curl -fsS -o /dev/null --max-time 2 "$HEALTH" && return 0
		sleep 1
	done
	return 1
}

# Stop first so the database files are consistent, then keep a copy: a new
# release may upgrade the schema, and the old binary refuses a newer one.
saved="$BACKUPS/$current-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$BACKUPS" "$saved"
systemctl stop "$SERVICE"
cp -p "$BIN" "$saved/memento"
for f in memento.db memento.db-wal memento.db-shm; do
	[[ -e $DATA/$f ]] && cp -p "$DATA/$f" "$saved/"
done

install -m 0755 "$work/memento-linux-$arch" "$BIN.new"
mv -f "$BIN.new" "$BIN"
systemctl start "$SERVICE"
if healthy; then
	log "running $latest; previous version saved in $saved"
	ls -1dt "$BACKUPS"/*/ | tail -n +$((KEEP + 1)) | xargs -r rm -rf
	exit 0
fi

log "$latest did not become healthy, restoring $current"
systemctl stop "$SERVICE"
cp -p "$saved/memento" "$BIN"
rm -f "$DATA/memento.db-wal" "$DATA/memento.db-shm"
for f in "$saved"/memento.db*; do
	cp -p "$f" "$DATA/"
done
systemctl start "$SERVICE"
healthy && log "restored $current" || log "restore of $current is not healthy either; check journalctl -u $SERVICE"
exit 1
