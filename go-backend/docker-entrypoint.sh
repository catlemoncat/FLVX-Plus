  dir=/app/data
  [ -d "$dir" ] || mkdir -p "$dir"

#!/bin/sh
# Entrypoint for the panel backend image.
#
# The image starts as root so that a data volume created by an older (root)
# release can be handed over to the unprivileged user; it then drops
# privileges with setpriv. Set PANEL_RUN_AS_ROOT=1 to keep running as root
# (needed only when /var/run/docker.sock is mounted for the legacy in-panel
# self-upgrade, which FLVX_PLUS_RELEASE_MANAGED=1 disables anyway).
set -eu

PANEL_USER=paneld
PANEL_UID=10001

if [ "$(id -u)" = "0" ] && [ "${PANEL_RUN_AS_ROOT:-0}" != "1" ]; then
  dir=/app/data
  [ -d "$dir" ] || mkdir -p "$dir"
  # Only touch ownership when it is wrong (first start after upgrading from a
  # root-only image); a recursive chown on a large volume is otherwise skipped.
  if [ "$(stat -c %u "$dir" 2>/dev/null || echo 0)" != "$PANEL_UID" ]; then
    chown -R "$PANEL_USER:$PANEL_USER" "$dir" || echo "warning: could not chown $dir; the panel may fail to write its database" >&2
  fi
  if [ -S /var/run/docker.sock ]; then
    echo "notice: /var/run/docker.sock is mounted but the panel runs as $PANEL_USER; set PANEL_RUN_AS_ROOT=1 if the in-panel self-upgrade must use it" >&2
  fi
  exec setpriv --reuid="$PANEL_UID" --regid="$PANEL_UID" --init-groups "$@"
fi

exec "$@"
