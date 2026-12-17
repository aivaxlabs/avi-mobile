import AVFoundation
import ComposableArchitecture
import UserNotifications

private actor AviMicrophone {
  private var recorder: AVAudioRecorder?

  func start() async -> Bool {
    guard recorder == nil, await AVAudioApplication.requestRecordPermission(), !Task.isCancelled else { return false }
    let session = AVAudioSession.sharedInstance()
    let url = URL.temporaryDirectory.appendingPathComponent("avi-\(UUID().uuidString).wav")
    do {
      try session.setCategory(.record, mode: .measurement)
      try session.setActive(true)
      let recorder = try AVAudioRecorder(url: url, settings: [
        AVFormatIDKey: kAudioFormatLinearPCM,
        AVSampleRateKey: 16_000,
        AVNumberOfChannelsKey: 1,
        AVLinearPCMBitDepthKey: 16,
        AVLinearPCMIsFloatKey: false,
        AVLinearPCMIsBigEndianKey: false
      ])
      guard recorder.record(forDuration: 150) else { throw CancellationError() }
      self.recorder = recorder
      return true
    } catch {
      removeAudio(at: url)
      try? session.setActive(false, options: .notifyOthersOnDeactivation)
      return false
    }
  }

  private func removeAudio(at url: URL) {
    do {
      try FileManager.default.removeItem(at: url)
    } catch {
      AppLog.voice.error("Couldn’t remove the temporary Avi recording.")
    }
  }

  func stop(keep: Bool) -> Data? {
    guard let recorder else { return nil }
    self.recorder = nil
    recorder.stop()
    defer {
      removeAudio(at: recorder.url)
      try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }
    guard keep, let data = try? Data(contentsOf: recorder.url),
          data.count > 44, data.count <= 5 * 1024 * 1024 else { return nil }
    return data
  }
}

nonisolated struct AviServices: Sendable {
  var savedOrigin: @Sendable () async -> String? = { nil }
  var login: @Sendable (AviLogin) async -> AviReply = { _ in AviReply() }
  var execute: @Sendable (AviRequest) async -> AviReply = { _ in AviReply() }
  var close: @Sendable (Bool) async -> Bool = { _ in true }
  var startRecording: @Sendable () async -> Bool = { false }
  var stopRecording: @Sendable (Bool) async -> Data? = { _ in nil }
  var authorize: @Sendable () async -> Bool = { false }
  var notify: @Sendable ([AviReply.Notice]) async -> Bool = { _ in true }

  static func live() -> Self {
    let session = AviSession()
    let microphone = AviMicrophone()
    return Self(
      savedOrigin: { await session.savedOrigin() },
      login: { await session.login($0) },
      execute: { await session.run($0) },
      close: { forget in
        _ = await microphone.stop(keep: false)
        return await session.close(forget: forget)
      },
      startRecording: { await microphone.start() },
      stopRecording: { await microphone.stop(keep: $0) },
      authorize: {
        (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])) == true
      },
      notify: { notices in
        for notice in notices {
          guard !Task.isCancelled else { return false }
          let content = UNMutableNotificationContent()
          content.title = "Avi"
          content.body = switch notice.kind {
          case "approval": "Approval requested. Respond on Avi Desktop."
          case "input": "A conversation needs your input. Respond on Avi Desktop."
          default: "A conversation finished."
          }
          content.sound = .default
          let request = UNNotificationRequest(identifier: "avi.\(notice.id)", content: content, trigger: nil)
          do {
            try await UNUserNotificationCenter.current().add(request)
          } catch {
            return false
          }
        }
        return true
      }
    )
  }
}

nonisolated extension AviServices: DependencyKey {
  static let liveValue = Self.live()
  static let testValue = Self()
}

nonisolated extension DependencyValues {
  var aviServices: AviServices {
    get { self[AviServices.self] }
    set { self[AviServices.self] = newValue }
  }
}
