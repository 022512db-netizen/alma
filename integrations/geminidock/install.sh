#!/usr/bin/env bash
# Install the GeminiDock bridge into a local directory (default /Applications/myalma).
# Usage: integrations/geminidock/install.sh [DEST]
set -euo pipefail

SRC="$(cd "$(dirname "$0")" && pwd)"
DEST="${1:-/Applications/myalma}"
UPSTREAM="${GEMINIDOCK_UPSTREAM:-https://github.com/hejingzhouai/geminidock.git}"
PIN=e0f7c71e9387062ebeb22c651f088eb21c1ef572
PATCH="$SRC/geminidock-upstream.patch"

[ "$(uname -m)" = arm64 ] || { echo "需要 Apple Silicon Mac" >&2; exit 1; }
[ -d /Applications/Gemini.app ] || { echo "未找到 /Applications/Gemini.app" >&2; exit 1; }
command -v swiftc >/dev/null || { echo "缺少 swiftc，请先运行 xcode-select --install" >&2; exit 1; }

mkdir -p "$DEST"
for f in geminidock_acp.py dock_backend.py dock_models.py dock_tools.py alma_tool_client.py register_geminidock.py; do
  install -m 644 "$SRC/$f" "$DEST/$f"
done

GD="$DEST/GeminiDock"
if [ ! -d "$GD/.git" ]; then
  git clone --quiet "$UPSTREAM" "$GD"
  git -C "$GD" checkout --quiet "$PIN"
fi
if git -C "$GD" apply --reverse --check "$PATCH" 2>/dev/null; then
  echo "GeminiDock 补丁已应用，跳过。"
elif git -C "$GD" diff --quiet && [ "$(git -C "$GD" rev-parse HEAD)" = "$PIN" ]; then
  git -C "$GD" apply "$PATCH"
else
  # Never overwrite someone else's local edits or a different upstream revision.
  echo "${GD} 有未知改动或不是固定版本 ${PIN}，请手动处理后重试。" >&2
  exit 1
fi

swiftc -O -framework Cocoa -framework ApplicationServices "$GD/ax_helper.swift" -o "$GD/gemini-ax-helper"
mkdir -p -m 700 "$DEST/Gemini工作区"

cat <<EOF
已安装到 ${DEST}。接下来手动完成：
1. 系统设置 → 隐私与安全性 → 辅助功能（或设备控制和数据访问）中允许 Alma。
2. Gemini.app → 设置 → 任务 → 关联的文件夹，添加 ${DEST}/Gemini工作区。
3. 准备专用会话并写入 ${DEST}/.geminidock-pool.json（格式见 geminidock-pool.example.json）。
4. 运行：cd "${DEST}" && /usr/bin/python3 -B register_geminidock.py
EOF
