#!/usr/bin/env bash
# Run in the installation directory. Never send a claim link to redirected logs.
set -euo pipefail
port="$(sed -n 's/^LR_HTTP_PORT=//p' .env | tail -1 | tr -d '\r')"
port="${port:-7373}"
[[ "$port" =~ ^[1-9][0-9]{0,4}$ ]] && ((port<=65535)) || exit 1
if ! [ -t 1 ]; then
  echo "First run: open /setup and use LR_SETUP_TOKEN from .env or run bash scripts/setup-link.sh in a private terminal."
  exit 0
fi
token="$(sed -n 's/^LR_SETUP_TOKEN=//p' .env | tail -1 | tr -d '\r')"
if ! [[ "$token" =~ ^[A-Za-z0-9_-]{24,128}$ ]]; then
  echo "Open /setup and enter the installation code from .env."
  exit 0
fi
ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
[ -n "$ip" ] || ip="$(ipconfig getifaddr en0 2>/dev/null || true)"
[[ "$ip" =~ ^[0-9]+(\.[0-9]+){3}$ ]] || ip=localhost
printf '\n  First run · 首次设置\n  Open privately over HTTPS or a trusted network. Keep this link secret.\n  请在可信网络打开下方专属链接，在网页设置管理员账号和密码。请勿分享链接。\n  http://%s:%s/setup#setup=%s\n\n' "$ip" "$port" "$token"
