#!/usr/bin/env bash
# 构建脚本：先构建前端，再用 Go 1.20.14 交叉编译出 Windows amd64 单文件 exe。
# 需要：bun、Go（支持 GOTOOLCHAIN 自动下载 go1.20.14；Win7 兼容必须 1.20.x）。
set -euo pipefail
cd "$(dirname "$0")"

export GOTOOLCHAIN="${GOTOOLCHAIN:-go1.20.14}"
export CGO_ENABLED=0

if [ "${SKIP_WEB:-0}" != "1" ]; then
  if ! command -v bun >/dev/null 2>&1; then
    echo "缺少 bun，请先安装：https://bun.sh" >&2
    exit 1
  fi
  echo "==> 构建前端 (web/dist)"
  if [ ! -d web/node_modules ]; then
    (cd web && bun install)
  fi
  (cd web && bun run build)
fi

mkdir -p dist

echo "==> 构建 Windows amd64 托盘版可执行文件（无控制台窗口，$(go version)）"
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/tzpython.exe ./cmd/tzpython
cp -f dist/tzpython.exe "dist/台州市中职Python技能测试程序.exe"

echo "==> 构建 Windows amd64 控制台调试版（保留命令行输出）"
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/tzpython-console.exe ./cmd/tzpython

echo "==> 构建当前平台可执行文件（便于本机测试）"
go build -trimpath -ldflags "-s -w" -o dist/tzpython-local ./cmd/tzpython

ls -lh dist/
