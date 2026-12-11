#!/usr/bin/env bash
# Dedicated SQLite release environment only. Does not manage upstream FLVX installations.
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/.." && pwd)
state=${PLUS_STATE_DIR:-"$HOME/.local/share/flvx-plus-release"}
[[ "$state" = /* && "$state" != / && "$state" != *$'\n'* ]] || { echo 'Use an absolute state directory.' >&2; exit 2; }
mkdir -p "$state"; state=$(realpath "$state"); chmod 700 "$state"
# Prevent ambient shell variables from overriding release metadata or saved secrets.
while IFS= read -r var; do case "$var" in PLUS_STATE_DIR) ;; PLUS_*|FLVX_PLUS_*) unset "$var";; esac; done < <(compgen -e)
command -v flock >/dev/null; exec 9>"$state/lock"; flock -n 9 || { echo 'Another release operation is running.' >&2; exit 2; }
command -v docker >/dev/null || { echo 'Docker is required.' >&2; exit 2; }
docker compose version >/dev/null; docker info >/dev/null
file="$state/runtime.env"; meta="$state/release.env"; project=flvx-plus-release
# Agent artifacts (install.sh, VERSION, gost-<arch>, gost-<arch>.sha256) served by the panel at /api/v1/public/agent/.
agentdir="$state/agent"; mkdir -p "$agentdir"; chmod 755 "$agentdir"
compose(){ PLUS_AGENT_DIR="$agentdir" docker compose --project-name "$project" --env-file "$file" --env-file "$meta" -f "$root/release/compose.yml" "$@"; }
fail(){ echo "$*" >&2; exit 1; }
valid_tag(){ [[ "$1" =~ ^[a-z0-9][a-z0-9._-]{0,63}$ ]]; }
valid_vol(){ [[ "$1" =~ ^flvx-plus-release-data-[a-f0-9]{16}$ ]]; }
field(){ local v; v=$(sed -n "s/^$1=//p" "$2"); [[ -n "$v" && "$v" != *$'\n'* ]] || return 1; printf '%s' "$v"; }
read_meta(){ tag=$(field PLUS_RELEASE_TAG "$meta"); vol=$(field PLUS_RELEASE_VOLUME "$meta"); valid_tag "$tag" && valid_vol "$vol" || fail 'Invalid release metadata.'; }
newvol(){ local v; v="flvx-plus-release-data-$(openssl rand -hex 8)"; docker volume create --label flvx.plus.release=1 "$v" >/dev/null; printf '%s' "$v"; }
write_meta(){ printf 'PLUS_RELEASE_TAG=%s\nPLUS_RELEASE_VOLUME=%s\n' "$1" "$2" > "$meta.tmp"; mv "$meta.tmp" "$meta"; }
verifyvol(){ [[ $(docker volume inspect --format '{{ index .Labels "flvx.plus.release" }}' "$1") == 1 ]] || fail 'Not a managed release volume.'; }
need_state(){ [[ -f "$file" && -f "$meta" ]] || fail 'Install dedicated instance first.'; read_meta; verifyvol "$vol"; }
images(){ docker image inspect "flvx-plus/backend:$1" "flvx-plus/frontend:$1" >/dev/null; }
# The release backend never performs in-panel self-upgrades, so the image is built without the docker CLI.
build(){ valid_tag "$1" || fail 'Invalid release tag'; if docker image inspect "flvx-plus/backend:$1" >/dev/null 2>&1 || docker image inspect "flvx-plus/frontend:$1" >/dev/null 2>&1; then fail 'Release tag already exists; choose a new tag.'; fi; docker build --build-arg WITH_DOCKER_CLI=0 -t "flvx-plus/backend:$1" "$root/go-backend"; docker build -t "flvx-plus/frontend:$1" "$root/vite-frontend"; }
need_buildx(){ docker buildx version >/dev/null 2>&1 || fail 'Docker Buildx is required for multi-arch agent builds (Docker 23+ ships it; otherwise install the docker-buildx-plugin package).'; }
backup(){
 need_state
 local dest cid was_running
 dest="$state/backups/$(date -u +%Y%m%dT%H%M%SZ)-$(openssl rand -hex 4)"; mkdir -p "$dest/data"
 cid=$(compose ps -aq backend); [[ -n "$cid" && "$cid" != *$'\n'* ]] || fail 'Backend container not found.'
 [[ $(docker inspect --format '{{ index .Config.Labels "com.docker.compose.project" }}' "$cid") == "$project" ]] || fail 'Unexpected container.'
 [[ $(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/app/data"}}{{.Name}}{{end}}{{end}}' "$cid") == "$vol" ]] || fail 'Unexpected data mount.'
 was_running=$(docker inspect --format '{{.State.Running}}' "$cid")
 compose stop backend >&2
 # Always resume original running state if snapshot failed.
 if ! docker cp "$cid:/app/data/." "$dest/data/" >&2 || ! cp "$file" "$dest/runtime.env" || ! cp "$meta" "$dest/release.env" || ! (cd "$dest" && find data -type f -print0 | sort -z | xargs -0 -r sha256sum && sha256sum runtime.env release.env) > "$dest/SHA256SUMS"; then
   [[ "$was_running" == true ]] && compose start backend >&2 || true
   fail 'Backup failed; incomplete directory must not be used.'
 fi
 [[ -s "$dest/data/gost.db" ]] || { [[ "$was_running" == true ]] && compose start backend >&2 || true; fail 'SQLite data file missing.'; }
 touch "$dest/COMPLETE"; chmod -R go-rwx "$dest"
 if [[ "$was_running" == true ]]; then compose start backend >&2 || fail "Backup saved at $dest but backend restart failed."; fi
 printf '%s\n' "$dest"
}
start(){ compose up -d --no-build --wait --wait-timeout 180; }
case "${1:-}" in
 build) [[ $# == 2 ]] || fail 'build TAG'; build "$2";;
 agent)
   # Build linux/amd64 + linux/arm64 agents into the served artifact directory (atomic replace).
   [[ $# -le 2 ]] || fail 'agent [VERSION]'; ver=${2:-plus-$(date -u +%Y%m%d%H%M%S)}; valid_tag "$ver" || fail 'Invalid agent version (lowercase letters, digits, . _ -)'
   need_buildx
   tmp=$(mktemp -d "$state/agent.tmp.XXXXXX")
   for arch in amd64 arm64; do
     docker build --platform "linux/$arch" --build-arg "AGENT_VERSION=$ver" -f "$root/release/Dockerfile.agent" --output "type=local,dest=$tmp" "$root/go-gost" || { rm -rf "$tmp"; fail "Agent build failed for $arch"; }
     [[ -s "$tmp/gost-$arch" ]] || { rm -rf "$tmp"; fail "Agent binary missing for $arch"; }
     (cd "$tmp" && sha256sum "gost-$arch" > "gost-$arch.sha256")
   done
   cp "$root/install.sh" "$tmp/install.sh"; printf '%s\n' "$ver" > "$tmp/VERSION"
   chmod 755 "$tmp"/gost-* "$tmp/install.sh"; chmod 644 "$tmp"/*.sha256 "$tmp/VERSION"
   # Replace files inside the served directory (a bind mount follows the inode, so the
   # directory itself must stay). Checksums first, then binaries, VERSION last: the .sha256
   # the panel hands to a node must always describe the binary that is already in place.
   published=(); for f in "$tmp"/*; do published+=("$(basename "$f")"); done
   for f in "$tmp"/gost-*.sha256 "$tmp"/gost-amd64 "$tmp"/gost-arm64 "$tmp/install.sh" "$tmp/VERSION"; do [[ -e "$f" ]] && mv -f "$f" "$agentdir/$(basename "$f")"; done
   for f in "$agentdir"/*; do n=$(basename "$f"); keep=0; for q in "${published[@]}"; do [[ "$n" == "$q" ]] && keep=1; done; (( keep )) || rm -f "$f"; done
   rmdir "$tmp"
   echo "Agent $ver published to $agentdir; a running panel serves it at /api/v1/public/agent/ without restart.";;
 install)
   [[ $# == 2 ]] && valid_tag "$2" || fail 'install TAG'; [[ ! -e "$file" && ! -e "$meta" ]] || fail 'Existing release state; use update.'
   [[ -z $(docker ps -aq --filter "label=com.docker.compose.project=$project") ]] || fail 'A release project already exists.'
   images "$2"; command -v openssl >/dev/null
   sed -e "s|^PLUS_JWT_SECRET=.*|PLUS_JWT_SECRET=$(openssl rand -hex 32)|" -e "s|^FLVX_PLUS_TOTP_KEY=.*|FLVX_PLUS_TOTP_KEY=$(openssl rand -base64 32)|" -e "s|^FLVX_PLUS_NOTIFICATION_KEY=.*|FLVX_PLUS_NOTIFICATION_KEY=$(openssl rand -base64 32)|" "$root/.env.plus.example" > "$file"
   # Base64 may contain / but sed uses |. No credentials printed.
   vol=$(newvol); write_meta "$2" "$vol"; start
   echo "Local-only panel: http://localhost:18080 (must match PLUS_WEBAUTHN_ORIGIN for Passkey) ; settings: $file";;
 backup) [[ $# == 1 ]] || fail 'backup'; backup;;
 update)
   [[ $# == 2 ]] && valid_tag "$2" || fail 'update TAG'; need_state; images "$2"; [[ "$tag" != "$2" ]] || fail 'Already using that release.'
   snap=$(backup); echo "Pre-update backup: $snap"
   # Metadata is committed only once the new release is up; on failure the previous tag is restored so
   # `status` keeps describing what is actually running (the volume may already be mutated, see message).
   prev_tag=$tag; write_meta "$2" "$vol"
   if ! start; then
     write_meta "$prev_tag" "$vol"
     echo "Update to $2 failed; release metadata reverted to $prev_tag. The data volume may already have been migrated by the new release: do not simply restart the old tag, use: release/manage.sh rollback $snap --confirm-restore" >&2
     exit 1
   fi;;
 down)
   [[ $# == 1 ]] || fail 'down'; need_state; compose down; echo "Stopped. Data volume $vol, settings and backups are kept; use start to resume.";;
 start)
   [[ $# == 1 ]] || fail 'start'; need_state; start;;
 logs)
   need_state; shift; compose logs --tail 200 "$@";;
 uninstall)
   [[ $# == 2 && "$2" == --confirm-delete-data ]] || fail 'uninstall --confirm-delete-data   (removes containers, the data volume, runtime.env, release metadata, agent artifacts and backups)'
   need_state
   compose down --volumes --remove-orphans || true
   docker volume rm "$vol" >/dev/null 2>&1 || true
   # Remove only volumes this script created (label check) in case rollback left old ones behind.
   while IFS= read -r v; do [[ -n "$v" ]] && valid_vol "$v" && docker volume rm "$v" >/dev/null 2>&1 || true; done < <(docker volume ls -q --filter label=flvx.plus.release=1)
   rm -rf "$state/backups" "$state/agent" "$file" "$meta"
   echo "Uninstalled. Images flvx-plus/backend:* and flvx-plus/frontend:* were kept; remove them with docker image rm if no longer needed.";;
 rollback)
   [[ $# == 3 && "$3" == --confirm-restore ]] || fail 'rollback BACKUP_DIRECTORY --confirm-restore'; need_state
   snap=$(realpath "$2"); [[ "$snap" == "$state/backups/"* && -f "$snap/COMPLETE" && -s "$snap/data/gost.db" ]] || fail 'Select a complete managed snapshot.'
   (cd "$snap" && sha256sum --check --status SHA256SUMS) || fail 'Backup checksum mismatch.'
   prior=$(field PLUS_RELEASE_TAG "$snap/release.env"); valid_tag "$prior" || fail 'Invalid backup tag'; images "$prior"
   oldvol=$vol; fresh=$(newvol)
   # Copy to a new volume; preserve the failed/current volume for inspection.
   docker run --rm --network none --mount "type=volume,src=$fresh,dst=/restore" --mount "type=bind,src=$snap/data,dst=/source,readonly" --entrypoint sh "flvx-plus/backend:$prior" -ec 'cp -a /source/. /restore/; test -s /restore/gost.db'
   compose stop backend frontend
   cp "$snap/runtime.env" "$file.tmp"; mv "$file.tmp" "$file"; write_meta "$prior" "$fresh"; start
   echo "Restored $prior; previous volume retained: $oldvol";;
 status) need_state; compose ps;;
 *) echo 'Usage: release/manage.sh build TAG | agent [VERSION] | install TAG | backup | update TAG | rollback BACKUP --confirm-restore | status | start | down | logs [SERVICE] | uninstall --confirm-delete-data'; exit 2;;
esac
