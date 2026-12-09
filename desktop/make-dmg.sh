#!/bin/bash
# 把已构建的 Osclean.app 打成 DMG（内含 /Applications 快捷方式）。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BUILD="$ROOT/desktop/build"
APP="$BUILD/Osclean.app"
VERSION="${VERSION:-0.1.0}"
STAGE="$BUILD/dmg"
DMG="$BUILD/Osclean-$VERSION.dmg"

if [ ! -d "$APP" ]; then
  echo "找不到 $APP，请先运行 make app" >&2
  exit 1
fi

rm -rf "$STAGE" "$DMG"
mkdir -p "$STAGE"
cp -R "$APP" "$STAGE/"
ln -s /Applications "$STAGE/Applications"

hdiutil create -volname "Osclean" -srcfolder "$STAGE" -ov -format UDZO "$DMG" >/dev/null
rm -rf "$STAGE"

echo "==> 完成：$DMG"
