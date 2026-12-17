import ComposableArchitecture
import SwiftUI

struct AviView: View {
  @Environment(\.dismiss) private var dismiss
  @Environment(\.scenePhase) private var phase
  @State private var store: StoreOf<AviFeature>

  init() {
    self.init(store: Store(initialState: AviFeature.State()) {
      AviFeature()
    } withDependencies: {
      $0.aviServices = .live()
    })
  }

  init(store: StoreOf<AviFeature>) {
    _store = State(initialValue: store)
  }

  var body: some View {
    NavigationStack {
      VStack(spacing: 0) {
        if store.busy { ProgressView().accessibilityLabel("Updating Avi") }
        if let error = store.error ?? store.tickError {
          HStack {
            Text(error).font(.callout)
            Spacer()
            Button("Dismiss") { store.send(.clearError) }
              .openCodeTapTarget()
          }
          .padding(.horizontal)
        }
        content
      }
      .navigationBarTitleDisplayMode(.inline)
      .toolbar {
        ToolbarItem(placement: .topBarLeading) {
          if store.page == .sidebar {
            Button("Close", systemImage: "xmark") { dismiss() }
          } else {
            Button("Conversations", systemImage: "sidebar.left") { store.send(.sidebar) }
              .disabled(!store.canNavigate)
          }
        }
      }
    }
    .onAppear { store.send(.appear) }
    .onDisappear { store.send(.disconnect(forget: false)) }
    .onChange(of: phase) { _, phase in
      if phase == .background { store.send(.finishRecording) }
    }
    .hidesFromProblemReports()
  }

  @ViewBuilder private var content: some View {
    if !store.connected {
      AviConnection(store: store)
        .navigationTitle("Avi App")
    } else if store.page == .chat, let chat = store.chat {
      AviConversation(store: store, chat: chat)
        .navigationTitle(chat.title)
    } else if store.page == .server, let server = store.server {
      AviServerView(server: server)
        .navigationTitle("Server")
    } else {
      sidebar.navigationTitle("Avi")
    }
  }

  private var sidebar: some View {
    Form {
      Section {
        if store.methods.contains("server:info") {
          Button("Server", systemImage: "server.rack") { store.send(.server) }
        }
        if store.methods.contains("conversations:create") {
          Button("New chat", systemImage: "square.and.pencil") { store.send(.create("")) }
        }
        if let chat = store.chat {
          Button(chat.title, systemImage: "bubble.left.fill") { store.send(.open(chat.id)) }
        }
      }
      .disabled(store.busy)
      ForEach(store.groups.indices, id: \.self) { index in
        let group = store.groups[index]
        Section(group.bots ? "Bots" : group.title) {
          ForEach(group.items) { conversation in
            Button(conversation.title) { store.send(.open(conversation.id)) }
              .foregroundStyle(.primary)
          }
          if !group.bots, !group.path.isEmpty, store.methods.contains("conversations:create") {
            Button("New chat here", systemImage: "plus") { store.send(.create(group.path)) }
          }
        }
        .disabled(store.busy)
      }
      Section {
        if store.supportsNotifications {
          Toggle("Local notifications", isOn: Binding(
            get: { store.notifications }, set: { store.send(.notifications($0)) }
          ))
        }
        Button("Disconnect") { store.send(.disconnect(forget: false)) }
      } header: {
        Text(store.origin ?? "Avi Desktop")
      } footer: {
        if store.supportsNotifications {
          Text("Alerts for completed chats, approvals and questions are available while connected. iOS may suspend the connection in the background.")
        }
      }
    }
    .toolbar {
      Button("Refresh", systemImage: "arrow.clockwise") { store.send(.refresh) }
        .disabled(store.busy)
    }
  }
}

private struct AviConnection: View {
  let store: StoreOf<AviFeature>
  @State private var origin = ""
  @State private var key = ""
  @State private var code = ""
  @Environment(\.scenePhase) private var phase

  var body: some View {
    Form {
      if let saved = store.origin {
        Section(saved) {
          Button("Reconnect") { store.send(.login(.saved)) }
          Button("Forget credential", role: .destructive) { store.send(.disconnect(forget: true)) }
        }
      }
      if let pairing = store.pairing {
        Section("Confirm this Avi tunnel") {
          Text(verbatim: pairing.origin).font(.headline).textSelection(.enabled)
          Button("Pair and connect") { store.send(.login(.pair(pairing))) }
          Button("Cancel", role: .cancel) { store.send(.cancelScan) }
        }
      } else if store.scanning {
        Section("Scan the Avi App code") {
          QRCodeCamera(isRunning: phase == .active, scansOnce: true) { store.send(.scanned($0)) }
            .aspectRatio(1, contentMode: .fit)
          Button("Cancel") { store.send(.cancelScan) }
        }
      } else {
        Section {
          Button("Scan QR code", systemImage: "qrcode.viewfinder") { store.send(.scan) }
          SecureField("Paste QR data", text: $code)
          if !code.isEmpty {
            Button("Review") {
              store.send(.scanned(code))
              code = ""
            }
          }
        } header: {
          Text("Pair with Avi Desktop")
        } footer: {
          Text("In Desktop settings, open Avi App and generate a one-time QR code. Verify the tunnel address before pairing.")
        }
        Section("Connect manually") {
          TextField("https://your-tunnel.example", text: $origin).keyboardType(.URL)
          SecureField("Avi API key", text: $key)
          Button("Connect") {
            store.send(.login(.manual(origin: origin, key: key)))
            key = ""
          }
          .disabled(!AviPairing.validOrigin(origin) || key.isEmpty)
        }
      }
    }
    .disabled(store.busy)
    .autocorrectionDisabled()
    .textInputAutocapitalization(.never)
    .privacySensitive()
  }
}

private struct AviServerView: View {
  let server: AviServer

  var body: some View {
    Form {
      Section("Profiles") {
        if server.profiles.isEmpty { Text("No profiles") }
        ForEach(server.profiles) { profile in
          LabeledContent(profile.name) {
            if server.activeProfileId == profile.id { Text("Active") }
            else { Text(profile.running ? "Running" : "Stopped") }
          }
        }
      }
      Section("Global MCP servers") {
        if server.mcpServers.isEmpty { Text("No global servers") }
        ForEach(server.mcpServers, id: \.name) { item in
          LabeledContent(item.name) {
            if item.enabled { Text("\(item.status) · \(item.toolCount) tools") }
            else { Text("Disabled") }
          }
        }
      }
      Section("Skills") {
        if server.skills.isEmpty { Text("No skills") }
        ForEach(server.skills.indices, id: \.self) { index in
          let skill = server.skills[index]
          LabeledContent(skill.name, value: skill.userInvocable ? "\(skill.scope) · User invocable" : skill.scope)
        }
      }
    }
  }
}
