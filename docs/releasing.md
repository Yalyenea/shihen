# Releasing Shihen

**English** · [简体中文](releasing.zh-CN.md)

Build desktop and Android packages from the same commit. Both use the version in [mygo.json](../mygo.json). Prefix the version with `v` for the GitHub tag, for example `v0.1.0`. The build commands produce files locally.

## Before building

1. Update `version` in `mygo.json` and add a matching second-level heading to [CHANGELOG.md](../CHANGELOG.md), for example `## [0.1.0] - 2026-12-29`. This section appears in the update window.
2. Run `just generate`, `go mod verify`, `CGO_ENABLED=0 just test`, and `go vet ./...`. Review the UI, translations, dependency licenses, and files to publish. Keep local settings and credentials out of Git.
3. Use a clean checkout for each build. Preserve the application identifiers, update public key, architecture names, and Android signing identity so existing installations can upgrade. Independently distributed forks need their own identifiers, repository, and keys.

## Desktop

Use a Mac with Xcode, NSIS (`makensis`), Go, and just. Point `UPDATE_KEY_FILE` at the private key that matches the public key in the repository. Supply the [MyGo update key](https://github.com/egoist/mygo/blob/v1.0.0-beta.14/docs/updates.md) only for the signing command. Keep an encrypted backup and keep the secret out of configuration files, shell history, and logs.

```sh
MYGO_UPDATER_PRIVATE_KEY="$(cat "$UPDATE_KEY_FILE")" just release-desktop
```

The output in `.tmp/release/` includes installers, update archives, `update-*.json` manifests, install scripts, and checksums for six platform and architecture combinations. MyGo can also produce delta packages when a previous version is available. The first release needs no deltas.

Update signatures are independent of operating system code signing. Configure Apple Developer ID, macOS notarization, and Windows Authenticode separately. Document any installation restrictions in the release notes.

## Android

Use a build host with a JDK, Android SDK, NDK, Go, jq, and just. Set `SHIHEN_ANDROID_KEYSTORE` to the release keystore path. The key alias is `shihen`. Set `MYGO_ANDROID_KEYSTORE_PASSWORD` in a protected environment variable and supply `MYGO_ANDROID_KEY_PASSWORD` if the key password differs.

```sh
just release-android
apk=".tmp/release/android/shihen-$(jq -r .version mygo.json).apk"
apksigner verify --verbose --print-certs "$apk"
zipalign -c -P 16 4 "$apk"
```

Check the package name (`com.shihen.app`), version, ABIs, non-debuggable flag, and signing certificate. The first release’s certificate has the SHA-256 fingerprint `ef988dfeadef365e764f3be2184af8d6aa70b75dbc66deba3a36a71c12b32c2f`.

Test installation, launch, permission prompts, and an in-place upgrade that preserves data. Copy the verified APK into `.tmp/release/android/` on the desktop build host and compare SHA-256 hashes before and after transfer. GitHub Releases only needs the APK for Android.

## GitHub Releases

On the desktop build host, run `just release-assets`. It checks the MyGo checksums, versions, download URLs, sizes, and signature fields. The last line gives the new directory containing the APK, update manifests, and desktop files. Run `shasum -a 256 -c SHA256SUMS` in that directory.

Push the verified commit to the default branch, tag the commit, and create a draft GitHub release for that tag. Write the release notes in English first, followed by Simplified Chinese. Upload only the files from the assembled directory. Check every filename, digest, and download link. Test installation and rejection of invalid signatures with an isolated older build before publishing the draft as the latest stable release.

After publication, fetch each `https://github.com/Yalyenea/shihen/releases/latest/download/update-<os>-<arch>.json` manifest anonymously. Check that the archives point to the correct tag. Installed clients use these manifests to detect newer stable versions, skip the same version, and reject downgrades.
