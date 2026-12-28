# 发布 Shihen

[English](releasing.md) · **简体中文**

桌面端与 Android 从同一份源码构建，共用 [mygo.json](../mygo.json) 的版本号。GitHub 标签在版本号前加 `v`，例如 `v0.1.0`。各构建命令只在本地生成文件。

## 发布前检查

1. 更新 `mygo.json` 的 `version`，在 [CHANGELOG.md](../CHANGELOG.md) 增加对应的二级标题，例如 `## [0.1.0] - 2026-12-29`。这段内容会显示在更新窗口中。
2. 运行 `just generate`、`go mod verify`、`CGO_ENABLED=0 just test` 和 `go vet ./...`。检查界面、语言目录、依赖许可和待公开的文件，确认本机配置与密钥不在 Git 中。
3. 在干净的发布版本上分别构建。保留应用标识、更新公钥、各平台的架构名称和 Android 签名，以便旧版本升级。独立分发的派生项目需要自己的应用标识、仓库和密钥。

## 桌面端

在装有 Xcode、NSIS（`makensis`）、Go 和 just 的 Mac 上构建。只在签名命令运行期间提供 [MyGo 更新密钥](https://github.com/egoist/mygo/blob/v1.0.0-beta.14/docs/updates.md)，不要把私钥写进配置、终端历史或日志。保留加密备份。

```sh
MYGO_UPDATER_PRIVATE_KEY="$(cat "$UPDATE_KEY_FILE")" just release-desktop
```

`UPDATE_KEY_FILE` 指向与仓库公钥配对的私钥。输出在 `.tmp/release/`，包括六种系统与架构组合的安装包、更新归档、`update-*.json`、安装脚本和校验清单。有旧版本时，MyGo 还会按需生成差分包。首次发布无需差分包。

更新签名与操作系统的代码签名是两件事。macOS 的 Developer ID 和公证、Windows 的 Authenticode 均需单独配置。发布说明应写明安装限制。

## Android

在配置好 JDK、Android SDK、NDK、Go、jq 和 just 的构建机上，设置 `SHIHEN_ANDROID_KEYSTORE` 为发布密钥库的路径，密钥别名为 `shihen`。用受保护的环境变量提供 `MYGO_ANDROID_KEYSTORE_PASSWORD`。密钥密码不同时还需提供 `MYGO_ANDROID_KEY_PASSWORD`。

```sh
just release-android
apk=".tmp/release/android/shihen-$(jq -r .version mygo.json).apk"
apksigner verify --verbose --print-certs "$apk"
zipalign -c -P 16 4 "$apk"
```

核对包名 `com.shihen.app`、版本、ABI、非调试标志与签名证书。首发 APK 的签名证书 SHA-256 为 `ef988dfeadef365e764f3be2184af8d6aa70b75dbc66deba3a36a71c12b32c2f`。验证安装、启动、权限提示和保留数据的覆盖升级。将验证过的 APK 放到汇总机的 `.tmp/release/android/`，核对传输前后的 SHA-256。GitHub 发布只需要 APK。

## GitHub Releases

在桌面构建机运行 `just release-assets`。它会核对 MyGo 的校验清单、更新版本、地址、包大小和签名字段，并把 APK、更新清单和桌面文件汇总到最后一行输出的新目录。进入该目录后用 `shasum -a 256 -c SHA256SUMS` 校验全部文件。

将验证过的提交推到主分支并创建对应标签。以该标签建立 GitHub Release 草稿，发布说明先写英文，再写简体中文。只上传汇总目录中的文件。逐项核对文件名、摘要和下载链接。用隔离的旧版验证更新安装及签名错误处理，再将草稿发布为最新正式版。

发布后以匿名请求检查 `https://github.com/Yalyenea/shihen/releases/latest/download/update-<系统>-<架构>.json`，核对各清单指向本次标签下的归档。已安装的客户端从这里检查稳定版更新，应能识别新版本、跳过相同版本并拒绝降级。
