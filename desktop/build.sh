#!/bin/bash
# 构建 Osclean.app：Go 后端 + SwiftUI 前端 + 图标 + ad-hoc 签名。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DESKTOP="$ROOT/desktop"
BUILD="$DESKTOP/build"
APP="$BUILD/Osclean.app"
VERSION="${VERSION:-0.1.0}"
APP_NAME="Osclean"

mkdir -p "$BUILD"

echo "==> 构建 Go 后端（arm64 + amd64 → universal）"
(cd "$ROOT" && CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o "$BUILD/osclean-arm64" .)
(cd "$ROOT" && CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$BUILD/osclean-amd64" .)
lipo -create -output "$BUILD/osclean-backend" "$BUILD/osclean-arm64" "$BUILD/osclean-amd64"

echo "==> 构建 SwiftUI 前端（arm64 + x86_64 → universal）"
ARM_BIN="$(swift build -c release --package-path "$DESKTOP" --triple arm64-apple-macosx14.0 --show-bin-path)"
swift build -c release --package-path "$DESKTOP" --triple arm64-apple-macosx14.0
X86_BIN="$(swift build -c release --package-path "$DESKTOP" --triple x86_64-apple-macosx14.0 --scratch-path "$DESKTOP/.build-x86_64" --show-bin-path)"
swift build -c release --package-path "$DESKTOP" --triple x86_64-apple-macosx14.0 --scratch-path "$DESKTOP/.build-x86_64"
lipo -create -output "$BUILD/OscleanDesktop" "$ARM_BIN/OscleanDesktop" "$X86_BIN/OscleanDesktop"

echo "==> 生成图标"
ICONSET="$BUILD/AppIcon.iconset"
rm -rf "$ICONSET"
mkdir -p "$ICONSET"
swift "$DESKTOP/Scripts/make-icon.swift" "$BUILD/icon-1024.png" >/dev/null

make_size() {
  local px="$1" name="$2"
  sips -z "$px" "$px" "$BUILD/icon-1024.png" --out "$ICONSET/$name" >/dev/null
}
make_size 16   icon_16x16.png
make_size 32   icon_16x16@2x.png
make_size 32   icon_32x32.png
make_size 64   icon_32x32@2x.png
make_size 128  icon_128x128.png
make_size 256  icon_128x128@2x.png
make_size 256  icon_256x256.png
make_size 512  icon_256x256@2x.png
make_size 512  icon_512x512.png
make_size 1024 icon_512x512@2x.png
iconutil -c icns "$ICONSET" -o "$BUILD/AppIcon.icns"

echo "==> 组装 $APP_NAME.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$BUILD/OscleanDesktop" "$APP/Contents/MacOS/$APP_NAME"
cp "$BUILD/osclean-backend" "$APP/Contents/Resources/osclean"
chmod +x "$APP/Contents/MacOS/$APP_NAME" "$APP/Contents/Resources/osclean"
cp "$BUILD/AppIcon.icns" "$APP/Contents/Resources/AppIcon.icns"

sed -e "s/__VERSION__/$VERSION/g" "$DESKTOP/Resources/Info.plist" > "$APP/Contents/Info.plist"

# ad-hoc 签名：本机运行足够；TCC（完全磁盘访问）按 Bundle ID 记住授权。
codesign --force --deep --sign - --identifier com.osclean.desktop "$APP" >/dev/null 2>&1 || \
  codesign --force --deep --sign - "$APP" >/dev/null

echo "==> 完成：$APP"
echo "    打开：open '$APP'"
