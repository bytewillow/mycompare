#!/usr/bin/env bash
# Runs inside an InstaBox box (Debian 13): installs Go, then vets, tests and
# builds MyCompare, starts it on the box's desktop while it is still running
# and screenshots it, then checks its frame rate while idle. Everything goes
# to ~/mycompare-verify.log.
set -u
cd "$(dirname "$0")/.."
LOG=~/mycompare-verify.log
: > "$LOG"
step() { echo; echo "===== $* =====" | tee -a "$LOG"; }
run()  { echo "\$ $*" >> "$LOG"; "$@" >> "$LOG" 2>&1; local rc=$?; echo "[exit $rc]" | tee -a "$LOG"; return $rc; }

step "Go"
if ! command -v go >/dev/null || ! go version | grep -qE 'go1\.(2[7-9]|[3-9][0-9])'; then
  V=$(curl -fsSL 'https://go.dev/dl/?mode=json' | grep -oE '"version": *"go[0-9.]+"' | head -1 | grep -oE 'go[0-9.]+')
  ARCH=$(dpkg --print-architecture)
  curl -fsSL "https://go.dev/dl/${V}.linux-${ARCH}.tar.gz" -o /tmp/go.tgz
  sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf /tmp/go.tgz
fi
export PATH=/usr/local/go/bin:$HOME/go/bin:$PATH
run go version

step "依赖（go mod tidy）"
run go mod tidy

step "go vet"
run go vet ./...

step "单元测试（internal/ 和主包）"
run go test ./internal/... -count=1
run go test . -count=1

step "编译整个程序"
run go build -o /tmp/mycompare .

step "打包（go tool mygo build）"
# 打包还会解码嵌入的图标资源（resources/icon.png），go build 不检查这个；
# 一个坏掉/截断的图标在这一步才会报错（曾经踩过："zlib: invalid checksum"）。
run go tool mygo build
PACK_OK=$?

step "在桌面上启动，程序运行时截图，再统计空闲时的重画频率"
if [ -x /tmp/mycompare ]; then
  # 后台启动，等窗口真的画出来再截图——程序退出后截图只会拍到空桌面。
  DISPLAY=:1 MYCOMPARE_DEBUG_FRAMES=1 /tmp/mycompare \
    examples/folders/left examples/folders/right >> "$LOG" 2>&1 &
  PID=$!
  sleep 3
  if kill -0 "$PID" 2>/dev/null; then
    if command -v scrot >/dev/null; then
      DISPLAY=:1 scrot ~/mycompare-screen.png && echo "截图已保存：~/mycompare-screen.png" | tee -a "$LOG"
    elif command -v import >/dev/null; then
      DISPLAY=:1 import -window root ~/mycompare-screen.png && echo "截图已保存：~/mycompare-screen.png" | tee -a "$LOG"
    else
      echo "没有 scrot 或 import，跳过截图" | tee -a "$LOG"
    fi
  else
    echo "程序在截图前就退出了，截图跳过" | tee -a "$LOG"
  fi
  # 再等一会儿看空闲时是否持续重画（MYCOMPARE_DEBUG_FRAMES 每秒打印一行）。
  sleep 15
  kill "$PID" 2>/dev/null
  wait "$PID" 2>/dev/null
  echo "[已停止]" | tee -a "$LOG"
else
  echo "没有编译出程序，跳过" | tee -a "$LOG"
fi

step "完成"
grep -E '^\[exit|^=====' "$LOG"
if [ "$PACK_OK" -ne 0 ]; then
  echo "警告：go tool mygo build 失败（见上面的 [exit $PACK_OK]），后面的启动截图用的是旧的 /tmp/mycompare，不代表当前代码。"
fi
