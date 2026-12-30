#!/usr/bin/env bash
set -euo pipefail

REPO_URL="${REPO_URL:-https://github.com/rashmitpankhania/personal-memory.git}"
APP_DIR="${APP_DIR:-$HOME/personal-memory}"

if ! command -v docker >/dev/null 2>&1; then
  curl -fsSL https://get.docker.com | sudo sh
  sudo usermod -aG docker "$USER"
fi

if ! command -v tailscale >/dev/null 2>&1; then
  curl -fsSL https://tailscale.com/install.sh | sudo sh
fi

if ! tailscale status >/dev/null 2>&1; then
  echo "Open the login link below and sign in with the same Tailscale account as your iPhone."
  sudo tailscale up
fi

if [ -d "$APP_DIR/.git" ]; then
  git -C "$APP_DIR" pull --ff-only
else
  git clone "$REPO_URL" "$APP_DIR"
fi
cd "$APP_DIR"

if [ ! -f .env ]; then
  umask 077
  echo "PM_API_TOKEN=$(openssl rand -hex 32)" > .env
fi

sudo docker compose --profile app up -d --build

for _ in $(seq 1 60); do
  curl -fsS http://127.0.0.1:8080/health >/dev/null 2>&1 && break
  sleep 2
done
curl -fsS http://127.0.0.1:8080/health
echo

sudo tailscale serve --bg 8080
tailscale serve status

echo
echo "API token (enter it in the iPhone app and the web app):"
cut -d= -f2 .env
