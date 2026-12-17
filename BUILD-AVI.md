# Build Avi Mobile

Once [build-avi.yml](.github/workflows/build-avi.yml) is on the default branch (`dev`), open **Actions → Build Avi Mobile → Run workflow**. The default is `ios`. Select `android` or `both` explicitly to build the APK. GitHub must allow Actions and hosted Linux/macOS runners for the fork. Pushes to `avi-orpc-validation` run only the unsigned iOS build and its AltStore publication, without changing `dev`. Both platforms run shared tests before packaging. The Intel `ios` job archives and saves the iPhone IPA first. The `ios-simulator` job reuses its bindings on Apple Silicon because RuneKit ships only arm64 simulator binaries. AltStore requires both jobs to pass, including the Avi and OpenCode pairing tests. If no ARM runner is available, the IPA remains an unverified Actions artifact. Only pushes to the validation branch in `aivaxlabs/avi-mobile` can update the public `altstore` prerelease after iOS succeeds. This does not publish to stores or deploy the relay. The inherited release, debug pre-release and relay publication jobs are restricted to the upstream repository.

Download each successful job's ZIP under **Artifacts** within seven days. Extract it and run `shasum -a 256 -c SHA256SUMS` (or `sha256sum -c SHA256SUMS`) in the extracted folder. Compare with the workflow summary.

| Artifact contents | Use |
| --- | --- |
| `avi-unsigned.apk` | Android release package. Sign before installing. |
| `avi-signed.apk` | Android sideload package. Updates require the same application ID and signing key. |
| `avi-unsigned.ipa` | Device build for inspection or later signing, not installable as-is and not a simulator app. |
| `avi-signed.ipa` | Apple Distribution export for App Store Connect. **Not** ad hoc, directly installable or uploaded. |

## AltStore Classic (iOS 26+)

After the first successful `altstore` job, open **Browse → Sources → +** in AltStore Classic, paste the URL below and choose **Avi Mobile**. Use AltServer for signing and refresh. This is not a notarized AltStore PAL distribution.

```text
https://github.com/aivaxlabs/avi-mobile/releases/download/altstore/source.json
```

The job checks the original unsigned IPA checksum, creates a separate app (`net.aivax.avi.mobile`) without the Share, Notifications or Widgets extensions, and derives permissions, size and hash from that final package. Each push advances the Classic version (`1.0.<workflow run number>`). The job verifies the public IPA before updating the JSON. The full device archive remains available as a CI artifact. Only use the source if you trust changes pushed to `avi-orpc-validation`.

## Optional signing

Each platform is independent. Only `dev` uses signing secrets. With no secrets for a platform the workflow labels the package `unsigned`; a partial or invalid configuration on `dev` fails that job instead of silently downgrading. Other branches produce unsigned artifacts. Protect `dev` and review all code, package dependencies and workflow changes before enabling secrets. Repository writers can change workflows; restrict write access. On public repositories signed artifacts are downloadable by signed-in users. Do not include private configuration in either app.

Use **Settings → Environments → avi-signing**. Restrict deployment branches to `dev` only, require reviewer approval, and add signing credentials as environment secrets only, not repository secrets. Keep `avi-unsigned` free of secrets. Encode binary files as single-line Base64; leave passwords unencoded. Never commit or log the originals or encoded values.

### Android

- `AVI_ANDROID_KEYSTORE_BASE64`: PKCS#12 keystore with exactly one private key for Avi.
- `AVI_ANDROID_KEYSTORE_PASSWORD`: nonempty password shared by the keystore and key.

The current release application ID is inherited (`ai.opencode.mobilecode`). An APK signed by a different key cannot replace an existing upstream install. Use a fork-owned ID and matching service configuration before independent distribution.

### iOS

The project still uses upstream IDs. **A new Apple team cannot sign those IDs just by adding secrets.** First provision fork-owned App IDs and update `ios/Project.swift`, extension IDs, entitlements, app group and Swift keychain access groups (including team prefixes) together. Review associated domains, communication notifications and production push capabilities. Keep the app target names and extension suffixes below. Check the signed app's capabilities against your own developer account.

- `AVI_IOS_P12_BASE64`: Apple Distribution certificate and private key exported as PKCS#12.
- `AVI_IOS_P12_PASSWORD`: nonempty export password.
- `AVI_IOS_APP_PROFILE_BASE64`: App Store Connect profile for `OpenCode` (base ID).
- `AVI_IOS_SHARE_PROFILE_BASE64`: `OpenCodeShare` (`.share`).
- `AVI_IOS_NOTIFICATIONS_PROFILE_BASE64`: `OpenCodeNotifications` (`.notifications`).
- `AVI_IOS_WIDGETS_PROFILE_BASE64`: `OpenCodeWidgets` (`.widgets`).

All four profiles must use the same team, team-based App ID prefix and certificate. [The signing helper](.github/workflows/avi-profiles.py) derives the team and maps profiles by target for archiving and by bundle ID for export. Device lists, enterprise, expired and development profiles are rejected. Only the IPA and checksum are uploaded, not the keychain, archive or export logs. Distribution profiles are embedded in the signed app by design.

## Reproduce the native build

From the repository root, use Go 1.26 and the relevant platform tools. Rebuild the bindings before invoking Gradle or generating the Xcode project; the generated libraries are not checked in.

**Android** — JDK 17, Android SDK `platforms;android-37.1`, build tools `37.0.0`, Android NDK (`ANDROID_HOME`, `ANDROID_NDK_HOME`):

```bash
(cd packages/avi && go test ./... && bash build.sh android)
(cd android && ./gradlew --no-daemon :app:assembleRelease)
```

Output: `android/app/build/outputs/apk/release/app-release-unsigned.apk`. CI checks ZIP integrity, manifest, DEX, arm64 Go JNI library, alignment and, when signed, `apksigner verify`.

**iOS** — Mac with the default Xcode on GitHub’s `macos-26-intel` runner and device SDK, iOS deployment target 26:

```bash
(cd packages/avi && go test ./... && bash build.sh ios)
cd ios
export APP_STORE=1
scripts/ensure-project.sh
xcodebuild -resolvePackageDependencies -project OpenCode.xcodeproj -scheme OpenCode
xcodebuild archive -project OpenCode.xcodeproj -scheme OpenCode -configuration Release \
  -destination 'generic/platform=iOS' -archivePath "$TMPDIR/Avi.xcarchive" \
  -skipMacroValidation -onlyUsePackageVersionsFromResolvedFile \
  CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO
```

`APP_STORE=1` selects the native build variant, not publication. CI wraps the unsigned device app in `Payload/` or performs a signed local Xcode export. It checks ZIP integrity and arm64 executables for the app and all three extensions, plus embedded profiles and code signatures for signed builds. These checks do not exercise device behavior or prove store acceptance.
