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
