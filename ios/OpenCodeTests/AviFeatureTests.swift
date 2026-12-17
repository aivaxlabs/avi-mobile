import ComposableArchitecture
import Foundation
import Testing
@testable import OpenCode

@MainActor
struct AviFeatureTests {
  private let chat = AviChat(
    id: "one", title: "First", parent: "", sides: [], methods: ["chat:send"], messages: [],
    running: false, model: "mic", effort: "high", mode: "plan", permission: "read_only"
  )
  private let catalog = AviCatalog(models: [
    .init(id: "mic", label: "provider/mic", efforts: ["high"], audio: true),
    .init(id: "text", label: "provider/text", efforts: [], audio: false)
  ])

  @Test func validatePairingOriginBeforeConfirmation() throws {
    let pairing = AviPairing(type: "avi-app", origin: "https://avi.example:8443", code: String(repeating: "x", count: 32), version: 1)
    let encoder = JSONEncoder()
    encoder.outputFormatting = [.withoutEscapingSlashes]
    let json = String(decoding: try encoder.encode(pairing), as: UTF8.self)
    #expect(AviPairing.parse(json) == pairing)
    for invalid in ["http://avi.example", "https://bad@avi.example", "https://avi.example/path", "https://avi.example?secret", "https://avi.example:65536"] {
      #expect(AviPairing.parse(json.replacingOccurrences(of: pairing.origin, with: invalid)) == nil)
    }
    #expect(AviPairing.parse(json.replacingOccurrences(of: "avi-app", with: "opencode")) == nil)
  }

  @Test func voiceNeedsAudioModelAndGoalsNeedTextAndMethod() throws {
    var current = chat
    var draft = AviDraft()
    draft.hydrate(chat, catalog: catalog)
    draft.audio = Data([1, 2, 3])
    let request = try #require(draft.submission(chat: current, catalog: catalog))
    let json = try JSONSerialization.jsonObject(with: JSONEncoder().encode(request)) as? [String: String]
    #expect(json?["audio"] == "AQID")
    #expect(json?["permission"] == "read_only")
    draft.mode = "pursuit"
    #expect(draft.submission(chat: current, catalog: catalog) == nil)
    draft.text = "Goal"
    #expect(draft.submission(chat: current, catalog: catalog) == nil)
    current.methods.append("goals:start")
    #expect(draft.submission(chat: current, catalog: catalog) != nil)
    draft.model = "text"
    draft.effort = ""
    #expect(draft.submission(chat: current, catalog: catalog) == nil)
  }

  @Test func ticksPreserveEditsAndFailuresKeepDraftWithoutRetry() async {
    var state = AviFeature.State()
    state.chat = chat
    state.catalog = catalog
    state.connected = true
    state.pending = .tick
    state.draft = AviDraft(text: "unsent", model: "text")
    let requests = LockIsolated<[AviRequest]>([])
    let failure = AviReply(error: "Disconnected")
    let store = TestStore(initialState: state) {
      AviFeature()
    } withDependencies: {
      $0.aviServices.execute = { request in
        requests.withValue { $0.append(request) }
        return failure
      }
    }
    await store.send(.received(.tick, AviReply(chat: chat))) { $0.pending = nil }
    await store.send(.submit) { $0.pending = .send }
    await store.receive(.received(.send, failure)) {
      $0.pending = nil
      $0.error = "Disconnected"
    }
    await store.finish()
    #expect(requests.value.map(\.text) == ["unsent"])
    #expect(requests.value.first?.model == "text")
  }

  @Test func revokedDiscoveryDisablesAlertsAndRejectsQueuedAction() async {
    var state = AviFeature.State()
    state.connected = true
    state.methods = ["server:info", "sidebar:status"]
    state.pending = .tick
    state.notifications = true
    let store = TestStore(initialState: state) { AviFeature() }
    await store.send(.server) { $0.queued = AviRequest(op: .server) }
    await store.send(.tick)
    await store.send(.received(.tick, AviReply(methods: []))) {
      $0.pending = nil
      $0.queued = nil
      $0.methods = []
      $0.notifications = false
      $0.error = "Conversation changed or disconnected. Check before retrying."
    }
    await store.send(.notifications(true))
    await store.send(.authorized(true))
    await store.send(.server)
    await store.send(.create(""))
    await store.finish()
  }

  @Test func openWaitsForPollAndIgnoresLatePoll() async {
    var state = AviFeature.State()
    state.connected = true
    state.pending = .tick
    state.tickError = "Temporary issue"
    let result = AviReply(chat: chat)
    let store = TestStore(initialState: state) {
      AviFeature()
    } withDependencies: {
      $0.aviServices.execute = { _ in result }
    }
    await store.send(.open("one")) { $0.queued = AviRequest(op: .open, id: "one") }
    await store.send(.received(.tick, AviReply())) {
      $0.tickError = nil
      $0.queued = nil
      $0.pending = .open
    }
    await store.receive(.received(.open, result)) {
      $0.pending = nil
      $0.page = .chat
      $0.chat = chat
      $0.draft.hydrate(chat, catalog: AviCatalog())
    }
    await store.send(.received(.tick, AviReply(error: "Obsolete")))
    await store.finish()
  }

  @Test func scannerRequiresExplicitConfirmation() async throws {
    let store = TestStore(initialState: AviFeature.State()) { AviFeature() }
    let pairing = AviPairing(type: "avi-app", origin: "https://avi.example", code: String(repeating: "a", count: 32), version: 1)
    let raw = try String(decoding: JSONEncoder().encode(pairing), as: UTF8.self)
    await store.send(.scanned(raw)) { $0.pairing = pairing }
    await store.send(.cancelScan) { $0.pairing = nil }
  }
}
