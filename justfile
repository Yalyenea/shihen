mygo := "go run github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo)"
signing_identity := '/usr/bin/lockf -k .tmp/signing.lock bash scripts/local-signing.sh'

default:
    @just --list

test:
    go test ./...

# 更新语言目录的 Go 代码
generate:
    {{mygo}} generate

# 监听源码变化，自动重编译并重启开发版
[macos]
dev:
    #!/bin/bash
    set -euo pipefail
    mkdir -p .tmp
    identity=$({{signing_identity}})
    GOFLAGS="${GOFLAGS:-} -buildvcs=false" exec {{mygo}} dev -sign "$identity"

[linux]
dev:
    {{mygo}} dev

[macos]
run: install open

[linux]
run:
    go run ./cmd/shihen

build:
    GOFLAGS="${GOFLAGS:-} -buildvcs=false" {{mygo}} build -skip-dmg

[macos]
sign: build
    #!/bin/bash
    set -euo pipefail
    identity=$({{signing_identity}})
    stage=".tmp/dist/darwin-$(go env GOARCH)/Shihen.app"
    codesign --force --timestamp=none --sign "$identity" "$stage/Contents/Resources/libSqlitecore.dylib"
    codesign --force --timestamp=none --sign "$identity" "$stage"
    codesign --verify --strict --deep "$stage"

[macos]
install: sign
    #!/bin/bash
    set -euo pipefail
    dest="$HOME/Applications/Shihen.app"
    stage=".tmp/dist/darwin-$(go env GOARCH)/Shihen.app"
    mkdir -p "$HOME/Applications"
    if [[ -e "$dest" ]]; then
        [[ $(plutil -extract CFBundleIdentifier raw "$dest/Contents/Info.plist") == com.shihen.app ]]
        if pgrep -f "^$dest/Contents/MacOS/Shihen( |$)" >/dev/null; then
            pkill -TERM -f "^$dest/Contents/MacOS/Shihen( |$)"
            for i in {1..60}; do
                pgrep -f "^$dest/Contents/MacOS/Shihen( |$)" >/dev/null || break
                sleep 0.1
            done
            if pgrep -f "^$dest/Contents/MacOS/Shihen( |$)" >/dev/null; then exit 1; fi
        fi
        mkdir -p .tmp/trash
        mv "$dest" "$(mktemp -d .tmp/trash/install.XXXXXX)/"
    fi
    ditto "$stage" "$dest"
    echo "$dest"

[macos]
open:
    open "$HOME/Applications/Shihen.app"

# 在已连接的 Android 设备上运行开发版
android:
    {{mygo}} dev -platform android

# 构建 arm64 Android 安装包
android-build:
    {{mygo}} build -platform android/arm64

# 构建桌面安装包、签名更新和校验清单，不上传
[macos]
release-desktop:
    #!/bin/bash
    set -euo pipefail
    : "${MYGO_UPDATER_PRIVATE_KEY:?Set MYGO_UPDATER_PRIVATE_KEY to the Shihen update signing key}"
    command -v makensis >/dev/null || { echo "Install NSIS to build the Windows installers." >&2; exit 1; }
    export GOFLAGS="${GOFLAGS:-} -buildvcs=false"
    unset MYGO_INSPECTOR
    {{mygo}} build -platform darwin/arm64,darwin/amd64,windows/amd64,windows/arm64,linux/amd64,linux/arm64 -o .tmp/release

# 用发布密钥构建 Android APK 和 AAB，保持开发构建使用的配置不变
release-android:
    #!/usr/bin/env bash
    set -euo pipefail
    : "${SHIHEN_ANDROID_KEYSTORE:?Set SHIHEN_ANDROID_KEYSTORE to the release keystore path}"
    : "${MYGO_ANDROID_KEYSTORE_PASSWORD:?Set MYGO_ANDROID_KEYSTORE_PASSWORD}"
    key=$(realpath "$SHIHEN_ANDROID_KEYSTORE")
    test -f "$key" && test -r "$key" || { echo "Cannot read the release keystore." >&2; exit 1; }
    mkdir -p .tmp
    stage=$(mktemp -d .tmp/android-release.XXXXXX)
    cp -R assets cmd internal resources go.mod go.sum LICENSE "$stage/"
    jq --arg key "$key" '.android.keystore = $key | .android.keyAlias = "shihen"' mygo.json > "$stage/mygo.json"
    export GOFLAGS="${GOFLAGS:-} -buildvcs=false"
    unset MYGO_INSPECTOR
    {{mygo}} build -platform android -o "$PWD/.tmp/release" "$stage"

# 汇总两个构建环境的发布文件，核对清单并生成 SHA256SUMS
release-assets:
    bash scripts/release-assets.sh
