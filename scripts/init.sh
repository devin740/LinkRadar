#!/usr/bin/env bash
# Initialise a deployment: generate .env with random secrets (never overwrites an existing
# .env). The first admin is admin / linkradar and must choose a new password at first login.
# Then run: docker compose up -d --build
set -euo pipefail
cd "$(dirname "$0")/.."

if [ -f .env ]; then
  echo ".env already exists; leaving it unchanged."
  echo "To create another admin: docker compose run --rm migrate admin create --username NAME"
  exit 0
fi
rand() { head -c 2048 /dev/urandom | LC_ALL=C tr -dc 'A-Za-z0-9' | head -c "$1"; }

cp .env.example .env
sed -i.bak \
  -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$(rand 32)|" \
  -e "s|^LR_INTERNAL_TOKEN=.*|LR_INTERNAL_TOKEN=$(rand 40)|" \
  .env
rm -f .env.bak
chmod 600 .env

cat <<EOF
Created .env with random secrets (mode 600).

  Admin user:     admin
  Admin password: linkradar   (you are asked to change it at the first login)

Next:
  docker compose up -d            # prebuilt image (or add --build to build from source)
  docker compose ps
  open http://<server>:8080/  (admin: /admin)
EOF
