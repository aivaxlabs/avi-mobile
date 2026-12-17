# Avi Mobile

**Avi App** is a separate native session alongside OpenCode. In Avi Desktop, enable Remote control, configure your own HTTPS tunnel with WebSocket forwarding, and open **Avi App** to generate a QR code. On the phone, choose **Avi App** during onboarding or in Settings, scan within five minutes and confirm the tunnel origin. Only accept an origin you control. Changing or deleting the associated Desktop key revokes access.

The phone uses ORPC Draft 2 directly, not the OpenCode endpoints. Local notifications require an active session and OS permission; this is not background push. Audio is sent as WAV to compatible models without local speech processing. See [the native session contract](packages/avi/bridge.md) and [APK and IPA builds](BUILD-AVI.md). Before building locally, install Go 1.26 and run `bash packages/avi/build.sh android` with the SDK/NDK and JDK 17 or `bash packages/avi/build.sh ios` on a Mac with Xcode. Generated libraries are not checked in.

## OpenCode Mobile

The OpenCode apps for iOS and Android, the notification relay, and the packages they share.

| Folder | What | Stack |
| --- | --- | --- |
| [ios/](ios/) | OpenCode for iOS | SwiftUI, TCA, Tuist-style `Project.swift` |
| [android/](android/) | OpenCode for Android | Kotlin, Jetpack Compose, Gradle |
| [relay/](relay/) | Notify relay: completion callbacks to APNs and FCM | Cloudflare Worker, Bun |
| [packages/voice-logs/](packages/voice-logs/) | Developer voice log sink | TypeScript, Worker |

## Branches and releases

Every change merges to `dev`. Each project ships on its own, from the workflows in
`.github/workflows`: the apps release from `dev` and are tagged `ios/v*` and `android/v*`. The relay
deploys its dev stage from `dev`, and the live relay when `production` is fast-forwarded from `dev`.
