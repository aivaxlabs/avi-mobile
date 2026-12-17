import ComposableArchitecture
import Foundation

@Reducer
struct AviFeature {
  enum Recording: Equatable { case idle, starting, recording, stopping }
  enum Page: Equatable { case sidebar, chat, server }
  private nonisolated enum CancelID: Hashable, Sendable { case connection, poll, audio, timer, permission, alerts }

  @ObservableState
  struct State: Equatable {
    var origin: String?
    var connected = false
    var scanning = false
    var pairing: AviPairing?
    var error: String?
    var tickError: String?
    var methods: [String] = []
    var catalog = AviCatalog()
    var groups: [AviGroup] = []
    var server: AviServer?
    var page = Page.sidebar
    var chat: AviChat?
    var draft = AviDraft()
    var drafts: [String: AviDraft] = [:]
    var recording = Recording.idle
    var notifications = false
    var pending: AviOperation?
    var queued: AviRequest?

    var supportsNotifications: Bool { connected && methods.contains("sidebar:status") }

    var selected: AviCatalog.Model? { catalog.models.first { $0.id == draft.model } }
    var busy: Bool { queued != nil || (pending != nil && pending != .tick) }
    var canNavigate: Bool { !busy && recording == .idle }
    // 2026-12-17: a tick may reconnect and replace either method list before the tap runs.
    func allows(_ request: AviRequest) -> Bool {
      switch request.op {
      case .send: submission == request
      case .stop: chat?.running == true && chat?.methods.contains("chat:stop") == true
      case .side: chat?.parent.isEmpty == true && chat?.methods.contains("side-chats:create") == true
      case .server: methods.contains("server:info")
      case .create: methods.contains("conversations:create")
      case .refresh, .open: true
      case .connect, .tick: false
      }
    }

    var submission: AviRequest? {
      guard canNavigate, let chat else { return nil }
      return draft.submission(chat: chat, catalog: catalog)
    }
  }

  enum Action: Equatable {
    case appear, saved(String?), disconnect(forget: Bool), clearError
    case scan, camera(Bool), scanned(String), cancelScan, login(AviLogin)
    case sidebar, server, refresh, open(String), create(String), side, stop
    case text(String), model(String, String), mode(String), permission(String), submit
    case record, started(Bool), finishRecording, recorded(Data?), removeAudio
    case notifications(Bool), authorized(Bool), notificationFailure, removalFailure
    case tick, received(AviOperation, AviReply)
    case copyTextTapped(String)
  }

  @Dependency(\.aviServices) private var services
  @Dependency(\.continuousClock) private var clock
  @Dependency(\.pairingCamera) private var camera
  @Dependency(\.haptics) private var haptics
  @Dependency(\.pasteboard) private var pasteboard

  var body: some Reducer<State, Action> {
    Reduce { state, action in
      switch action {
      case let .copyTextTapped(text):
        haptics.play(.tap)
        return .run { [pasteboard] _ in await pasteboard.setString(text) }
      case .appear:
        return .run { [services] send in await send(.saved(services.savedOrigin())) }
          .cancellable(id: CancelID.connection)
      case let .saved(origin):
        state.origin = origin
      case let .disconnect(forget):
        state = State()
        return .concatenate(
          .merge(
            .cancel(id: CancelID.connection), .cancel(id: CancelID.poll),
            .cancel(id: CancelID.audio), .cancel(id: CancelID.timer),
            .cancel(id: CancelID.permission), .cancel(id: CancelID.alerts)
          ),
          .run { [services] send in
            if !(await services.close(forget)) { await send(.removalFailure) }
            await send(.saved(services.savedOrigin()))
          }
        )
      case .clearError:
        state.error = nil
        state.tickError = nil
      case .scan:
        return .run { [camera] send in await send(.camera(camera.requestAccess() == .authorized)) }
          .cancellable(id: CancelID.permission)
      case let .camera(available):
        state.scanning = available
        if !available { state.error = "Camera unavailable. Paste the Avi code or use an API key." }
      case let .scanned(raw):
        state.scanning = false
        state.pairing = AviPairing.parse(raw)
        state.error = state.pairing == nil ? "Use a pairing code from Avi Desktop → Avi App." : nil
      case .cancelScan:
        state.scanning = false
        state.pairing = nil
      case let .login(login):
        guard !state.connected, state.pending == nil else { return .none }
        state.pairing = nil
        state.error = nil
        state.pending = .connect
        return .run { [services] send in
          let reply = await services.login(login)
          await send(.received(.connect, reply))
          if reply.error != nil { await send(.saved(services.savedOrigin())) }
        }.cancellable(id: CancelID.connection)
      case .sidebar:
        if state.canNavigate { state.page = .sidebar }
      case .server:
        guard state.methods.contains("server:info") else { return .none }
        return request(.init(op: .server), state: &state)
      case .refresh:
        return request(.init(op: .refresh), state: &state)
      case let .open(id):
        if state.chat?.id == id, state.canNavigate {
          state.page = .chat
          return .none
        }
        return request(.init(op: .open, id: id), state: &state)
      case let .create(path):
        guard state.methods.contains("conversations:create"),
              path.isEmpty || state.groups.contains(where: { !$0.bots && $0.path == path }) else { return .none }
        return request(.init(op: .create, path: path), state: &state)
      case .side:
        guard let chat = state.chat, chat.parent.isEmpty, chat.methods.contains("side-chats:create") else { return .none }
        return request(.init(op: .side, id: chat.id), state: &state)
      case .stop:
        guard let chat = state.chat, chat.running, chat.methods.contains("chat:stop") else { return .none }
        return request(.init(op: .stop, id: chat.id), state: &state)
      case let .text(value):
        if !state.busy { state.draft.text = value }
      case let .model(id, effort):
        guard state.canNavigate, let model = state.catalog.models.first(where: { $0.id == id }),
              effort.isEmpty || model.efforts.contains(effort) else { return .none }
        state.draft.model = id
        state.draft.effort = effort
        haptics.play(.selection)
      case let .mode(value):
        guard AviDraft.modes.contains(value) else { return .none }
        state.draft.mode = value
        haptics.play(.selection)
      case let .permission(value):
        guard AviDraft.permissions.contains(value) else { return .none }
        state.draft.permission = value
        haptics.play(.selection)
      case .submit:
        guard let request = state.submission else { return .none }
        haptics.play(.tap)
        return self.request(request, state: &state)
      case .record:
        guard state.canNavigate, state.selected?.audio == true, state.draft.audio == nil else { return .none }
        state.recording = .starting
        haptics.play(.tap)
        return .run { [services] send in await send(.started(services.startRecording())) }
          .cancellable(id: CancelID.audio)
      case let .started(started):
        state.recording = started ? .recording : .idle
        guard started else {
          state.error = "Couldn’t start recording. Check microphone access in Settings."
          return .none
        }
        return .run { [clock] send in
          try await clock.sleep(for: .seconds(150))
          await send(.finishRecording)
        }.cancellable(id: CancelID.timer)
      case .finishRecording:
        guard state.recording == .recording else { return .none }
        state.recording = .stopping
        return .merge(
          .cancel(id: CancelID.timer),
          .run { [services] send in await send(.recorded(services.stopRecording(true))) }
            .cancellable(id: CancelID.audio)
        )
      case let .recorded(data):
        state.recording = .idle
        state.draft.audio = data
        if data == nil { state.error = "Couldn’t read recording." }
      case .removeAudio:
        state.draft.audio = nil
      case let .notifications(enabled):
        state.notifications = false
        guard enabled, state.supportsNotifications else { return .cancel(id: CancelID.alerts) }
        return .run { [services] send in await send(.authorized(services.authorize())) }
          .cancellable(id: CancelID.alerts)
      case let .authorized(allowed):
        guard state.supportsNotifications else { return .none }
        state.notifications = allowed
        if !allowed { state.error = "Allow notifications in iOS Settings to receive alerts." }
      case .notificationFailure:
        state.error = "Couldn’t deliver local alerts."
      case .removalFailure:
        state.error = "Couldn’t remove the saved credential."
      case .tick:
        guard state.connected, state.pending == nil else { return .none }
        return request(.init(op: .tick), state: &state)
      case let .received(op, reply):
        guard state.pending == op else { return .none }
        state.pending = nil
        let updates = apply(reply, operation: op, state: &state)
        guard op == .tick, let queued = state.queued else { return updates }
        state.queued = nil
        guard reply.error == nil, state.allows(queued) else {
          state.error = "Conversation changed or disconnected. Check before retrying."
          return updates
        }
        return .merge(updates, request(queued, state: &state))
      }
      return .none
    }
  }

  private func request(_ request: AviRequest, state: inout State) -> Effect<Action> {
    guard state.connected, request.op == .tick || state.canNavigate else { return .none }
    if state.pending == .tick {
      state.queued = request
      return .none
    }
    guard state.pending == nil else { return .none }
    state.pending = request.op
    if request.op != .tick { state.error = nil }
    return .run { [services] send in
      await send(.received(request.op, services.execute(request)))
    }.cancellable(id: CancelID.connection)
  }

  private func apply(_ reply: AviReply, operation: AviOperation, state: inout State) -> Effect<Action> {
    if operation == .tick { state.tickError = reply.error }
    if let error = reply.error {
      if operation != .tick { state.error = error }
      return .none
    }
    if let methods = reply.methods {
      state.methods = methods
      if !methods.contains("sidebar:status") { state.notifications = false }
      if !methods.contains("server:info") {
        state.server = nil
        if state.page == .server { state.page = .sidebar }
      }
    }
    if let catalog = reply.catalog { state.catalog = catalog }
    if let groups = reply.groups { state.groups = groups }
    if let server = reply.server {
      state.server = server
      state.page = .server
    }
    if let chat = reply.chat {
      if operation != .tick {
        if let previous = state.chat {
          state.drafts[previous.id] = state.draft
        }
        state.draft = AviDraft()
        state.draft.hydrate(chat, catalog: state.catalog)
        if let draft = state.drafts.removeValue(forKey: chat.id) { state.draft = draft }
        state.page = .chat
      }
      if operation != .tick || state.chat?.id == chat.id { state.chat = chat }
    }
    switch operation {
    case .connect:
      state.origin = reply.origin
      state.connected = true
      return .run { [clock] send in
        for await _ in clock.timer(interval: .seconds(1)) { await send(.tick) }
      }.cancellable(id: CancelID.poll, cancelInFlight: true)
    case .send:
      state.draft.text = ""
      state.draft.audio = nil
    case .tick:
      if !state.supportsNotifications { return .cancel(id: CancelID.alerts) }
      if state.notifications, let notices = reply.notifications, !notices.isEmpty {
        return .run { [services] send in
          if !(await services.notify(notices)) { await send(.notificationFailure) }
        }.cancellable(id: CancelID.alerts)
      }
    default:
      break
    }
    return .none
  }
}
