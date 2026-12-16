#!/bin/bash
# 细胞档案 CellArchive v4 · 细胞培养与实验管理
# macOS 一键启动脚本：双击即可运行。
# 需要先有 Go 版程序：release/CellArchive-macos-<arch>（或自己用 go build 编译）。

cd "$(dirname "$0")" || exit 1

BOLD=$'\033[1m'
RED=$'\033[31m'
GREEN=$'\033[32m'
YELLOW=$'\033[33m'
RESET=$'\033[0m'

# 出错时停住，让双击打开的用户能看清提示（窗口关掉就看不到原因了）
fail() {
  echo
  echo "${RED}${BOLD}启动失败：${RESET}$1"
  echo
  if [ -n "$2" ]; then
    echo "$2"
    echo
  fi
  echo "你可以把上面的内容截图发给管理员。"
  echo
  read -r -p "按回车键关闭窗口..." _
  exit 1
}

ok()   { echo "${GREEN}  ✓${RESET} $1"; }
step() { echo "${BOLD}[$1/2]${RESET} $2"; }

echo "============================================================"
echo "  ${BOLD}细胞档案 CellArchive v4${RESET} · 细胞培养与实验管理"
echo "============================================================"
echo

# ---------------------------------------------------------------- 1. 找程序
step 1 "检查运行环境..."

export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"

ARCH="$(uname -m)"
case "$ARCH" in
  arm64)  BIN_ARCH="arm64" ;;
  x86_64) BIN_ARCH="amd64" ;;
  *)      BIN_ARCH="" ;;
esac

APP=""
for candidate in \
  "release/CellArchive-macos-${BIN_ARCH}" \
  "release/CellArchive-macos" \
  ".tools/build/CellArchive-macos-${BIN_ARCH}" \
  ".tools/build/CellArchive"; do
  if [ -n "$candidate" ] && [ -x "$candidate" ]; then
    APP="$candidate"
    break
  fi
done

if [ -z "$APP" ]; then
  fail "没有找到 CellArchive 程序（当前架构：${ARCH:-未知}）。" \
"请把 release 目录里的 CellArchive-macos 可执行文件放到项目根目录的 release/ 下，
或者自己编译：
  go build -o .tools/build/CellArchive ./cmd/celltracker"
fi
ok "程序：$APP"

# ---------------------------------------------------------------- 2. 启动
step 2 "启动服务..."
echo
echo "  启动后请按提示在浏览器里手动打开地址。"
echo "  使用期间请保持这个窗口开着；关掉窗口就是退出程序。"
echo "  按 ${BOLD}Ctrl+C${RESET} 也可以停止服务。"
echo

"$APP" --no-browser
EXIT_CODE=$?

echo
if [ $EXIT_CODE -ne 0 ]; then
  echo "${YELLOW}服务已退出（代码 $EXIT_CODE）。${RESET}"
  echo "如果是端口被占用，请修改 config.json 里的 port 后重新运行。"
else
  echo "服务已停止。"
fi
read -r -p "按回车键关闭窗口..." _
