#!/usr/bin/env bash
# Run on your own computer, where the instabox CLI is signed in, from the
# folder holding mycompare/. Uses the account's one box (agent-browser-07dz),
# copies the project in, verifies it there, and copies the log back.
set -euo pipefail
BOX=${BOX:-agent-browser-07dz}
HERE=$(cd "$(dirname "$0")/.." && pwd)

instabox whoami >/dev/null || instabox login
instabox get "$BOX" --json >/dev/null 2>&1 || instabox create --name "$BOX"

tar -C "$(dirname "$HERE")" -czf /tmp/mycompare.tgz "$(basename "$HERE")"
instabox cp /tmp/mycompare.tgz "$BOX":/data/home/mycompare.tgz
instabox exec "$BOX" --cwd /data/home -- 'rm -rf mycompare && tar xzf mycompare.tgz'

# Downloading Go and MyGo, and building, can take longer than exec allows.
instabox exec "$BOX" --background --cwd /data/home -- 'bash mycompare/scripts/verify-in-box.sh'
instabox jobs wait "$BOX" || true

instabox pull "$BOX" /data/home/mycompare-verify.log
instabox pull "$BOX" /data/home/mycompare-screen.png 2>/dev/null || true
echo
grep -E '^\[exit|^=====' mycompare-verify.log
echo "完整日志：$(pwd)/mycompare-verify.log"
