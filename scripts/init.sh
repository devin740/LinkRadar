#!/usr/bin/env bash
# Initialise a deployment: generate .env with random secrets (never overwrites an existing
# .env) and print the admin credentials once. Then run: docker compose up -d --build
set -euo pipefail
cd "$(dirname "$0")/.."

if [ -f .env ]; then
  echo ".env already exists; leaving it unchanged."
  echo "To create another admin: docker compose run --rm migrate admin create --username NAME"
  exit 0
fi
rand() { openssl rand -base64 48 | tr -dc 'A-Za-z0-9' | head -c "$1"; }

ADMIN_USER="${ADMIN_USER:-admin}"
ADMIN_PASSWORD="$(rand 24)"
cp .env.example .env
sed -i.bak \
  -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$(rand 32)|" \
  -e "s|^LR_INTERNAL_TOKEN=.*|LR_INTERNAL_TOKEN=$(rand 40)|" \
  -e "s|^LR_ADMIN_USER=.*|LR_ADMIN_USER=${ADMIN_USER}|" \
  -e "s|^LR_ADMIN_PASSWORD=.*|LR_ADMIN_PASSWORD=${ADMIN_PASSWORD}|" \
  .env
rm -f .env.bak
chmod 600 .env

cat <<EOF
Created .env with random secrets (mode 600).

  Admin user:     ${ADMIN_USER}
  Admin password: ${ADMIN_PASSWORD}

The admin is created by the 'migrate' service on first start. After you have logged in you may
remove LR_ADMIN_PASSWORD from .env (it is only used to create a missing admin).

Next:
  docker compose up -d --build
  docker compose ps
  open http://<server>:8080/  (admin: /admin)
EOF
