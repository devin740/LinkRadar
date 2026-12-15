#!/usr/bin/env bash
# LinkRadar one-line installer.
#
#   curl -fsSL https://raw.githubusercontent.com/devin740/LinkRadar/main/scripts/install.sh | bash
#
# Options (environment variables):
#   LINKRADAR_DIR   install directory            (default: ~/linkradar)
#   LINKRADAR_REF   branch or tag to install      (default: main)
#   LR_HTTP_PORT    web port                      (default: 8080)
#   LINKRADAR_BUILD 1 = build from source instead of pulling the prebuilt image
#
# Running it again upgrades an existing installation in place; .env and data are kept.
set -euo pipefail

REPO="devin740/LinkRadar"
DIR="${LINKRADAR_DIR:-$HOME/linkradar}"
REF="${LINKRADAR_REF:-main}"
PORT="${LR_HTTP_PORT:-8080}"

c_ok=$'\033[32m'; c_warn=$'\033[33m'; c_err=$'\033[31m'; c_dim=$'\033[2m'; c_b=$'\033[1m'; c_0=$'\033[0m'
step() { printf '%s==>%s %s\n' "$c_b" "$c_0" "$*"; }
ok()   { printf '%s✔%s %s\n' "$c_ok" "$c_0" "$*"; }
warn() { printf '%s!%s %s\n' "$c_warn" "$c_0" "$*"; }
die()  { printf '%s✘ %s%s\n' "$c_err" "$*" "$c_0" >&2; exit 1; }

cat <<'BANNER'

   _     _       _    ____           _
  | |   (_)_ __ | | _|  _ \ __ _  __| | __ _ _ __
  | |   | | '_ \| |/ / |_) / _` |/ _` |/ _` | '__|
  | |___| | | | |   <|  _ < (_| | (_| | (_| | |
  |_____|_|_| |_|_|\_\_| \_\__,_|\__,_|\__,_|_|

  The radar for everything online — search once, find it all.

BANNER

# ---- requirements ----------------------------------------------------------
command -v docker >/dev/null 2>&1 || die "Docker is required. Install it first: https://docs.docker.com/engine/install/  (or: curl -fsSL https://get.docker.com | sh)"
docker compose version >/dev/null 2>&1 || die "Docker Compose v2 is required (the 'docker compose' command)."
docker info >/dev/null 2>&1 || die "Cannot talk to the Docker daemon. Start Docker, or run this script as a user in the 'docker' group."
command -v curl >/dev/null 2>&1 || die "curl is required."
ok "Docker $(docker version --format '{{.Server.Version}}' 2>/dev/null) with Compose $(docker compose version --short 2>/dev/null)"

# ---- fetch or update the release ---------------------------------------------
mkdir -p "$DIR"
cd "$DIR"
if [ -d .git ] && command -v git >/dev/null 2>&1; then
  step "Updating $DIR ($REF)"
  git fetch --quiet --depth 1 origin "$REF" && git checkout --quiet -B "$REF" FETCH_HEAD
else
  step "Downloading LinkRadar ($REF) into $DIR"
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  curl -fsSL "https://codeload.github.com/$REPO/tar.gz/$REF" | tar -xz -C "$tmp" --strip-components=1 \
    || die "Download failed. Check the network, or set LINKRADAR_REF to an existing branch or tag."
  # keep the local configuration and anything the user added; replace the release files
  (cd "$tmp" && tar -cf - .) | tar -xf -
fi
ok "Release files ready"

# ---- configuration -----------------------------------------------------------
if [ ! -f .env ]; then
  step "Creating .env with random secrets"
  ./scripts/init.sh >/dev/null
  ok ".env created (mode 600)"
else
  ok "Keeping existing .env"
fi
if [ -n "${LR_HTTP_PORT:-}" ]; then
  if grep -q '^LR_HTTP_PORT=' .env; then sed -i.bak "s|^LR_HTTP_PORT=.*|LR_HTTP_PORT=$PORT|" .env && rm -f .env.bak; else echo "LR_HTTP_PORT=$PORT" >> .env; fi
fi
PORT="$(grep -E '^LR_HTTP_PORT=' .env | tail -1 | cut -d= -f2)"; PORT="${PORT:-8080}"

# ---- start -------------------------------------------------------------------
build=0
if [ "${LINKRADAR_BUILD:-0}" = "1" ]; then
  build=1
else
  step "Pulling images"
  if ! docker compose pull --quiet 2>/dev/null; then
    warn "The prebuilt image is not available here; building from source instead (a few minutes)."
    build=1
  fi
fi
if [ "$build" = "1" ]; then
  if ! grep -q '^GOPROXY=' .env && ! curl -fsS -m 6 -o /dev/null https://proxy.golang.org/ 2>/dev/null; then
    echo "GOPROXY=https://goproxy.cn,direct" >> .env
    warn "proxy.golang.org is unreachable; using goproxy.cn for Go modules."
  fi
  step "Building and starting"
  docker compose up -d --build --remove-orphans
else
  step "Starting"
  docker compose up -d --remove-orphans
fi

# ---- wait until ready --------------------------------------------------------
step "Waiting for LinkRadar to become ready"
for _ in $(seq 1 90); do
  if curl -fsS -m 3 -o /dev/null "http://127.0.0.1:$PORT/readyz" 2>/dev/null; then ready=1; break; fi
  sleep 2
done
[ "${ready:-0}" = "1" ] || die "LinkRadar did not become ready in 3 minutes. See: cd $DIR && docker compose logs --tail 100 web migrate"

# hostname -I is unavailable on macOS. A display-only lookup must not abort
# a successful installation under set -e and pipefail.
ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
[ -n "$ip" ] || ip="$(ipconfig getifaddr en0 2>/dev/null || true)"
[ -n "$ip" ] || ip="localhost"

cat <<EOF

${c_ok}${c_b}LinkRadar is running.${c_0}

  Site    http://$ip:$PORT/
  Admin   http://$ip:$PORT/admin
          user ${c_b}admin${c_0} / password ${c_b}linkradar${c_0}  — you will be asked to change it at first login

  Collection starts by itself; the first resources appear within minutes.

${c_dim}Manage:   cd $DIR, then: docker compose ps · docker compose logs -f worker · docker compose down
Upgrade:  run this installer again
Docs:     https://github.com/$REPO${c_0}

EOF
