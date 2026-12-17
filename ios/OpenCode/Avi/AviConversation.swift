import ComposableArchitecture
import SwiftUI

struct AviConversation: View {
  let store: StoreOf<AviFeature>
  let chat: AviChat
  @State private var showsModels = false

  var body: some View {
    AviTranscript(messages: chat.messages) { text in store.send(.copyTextTapped(text)) }
      .id(chat.id)
      .overlay {
        if chat.messages.isEmpty {
          ContentUnavailableView("New chat", systemImage: "bubble.left.and.bubble.right")
        }
      }
      .safeAreaInset(edge: .bottom) { composer }
      .toolbar {
        ToolbarItem(placement: .topBarTrailing) { sideChats }
      }
      .sheet(isPresented: $showsModels) { AviModelPicker(store: store) }
  }

  private var sideChats: some View {
    Menu("Side chats", systemImage: "bubble.left.and.bubble.right") {
      if !chat.parent.isEmpty {
        Button("Back to parent") { store.send(.open(chat.parent)) }
      } else if chat.methods.contains("side-chats:create") {
        Button("New side chat", systemImage: "plus") { store.send(.side) }
      }
      ForEach(chat.sides) { side in
        Button(side.title) { store.send(.open(side.id)) }
      }
    }
    .disabled(!store.canNavigate || (chat.parent.isEmpty && chat.sides.isEmpty && !chat.methods.contains("side-chats:create")))
  }

  private var composer: some View {
    VStack(spacing: 4) {
      if chat.running { ProgressView("Working…") }
      if store.draft.audio != nil {
        HStack {
          Label(store.selected?.audio == true ? "Audio attached" : "Select an audio model", systemImage: "waveform")
          Spacer()
          Button("Remove") { store.send(.removeAudio) }
            .openCodeTapTarget()
        }
      }
      HStack {
        Button(store.selected?.label ?? "Select model", systemImage: "cpu") { showsModels = true }
          .lineLimit(1)
          .openCodeTapTarget()
        Spacer(minLength: 0)
        Picker("Mode", selection: Binding(get: { store.draft.mode }, set: { store.send(.mode($0)) })) {
          ForEach(AviDraft.modes, id: \.self) { mode in
            if !["goal", "pursuit"].contains(mode) || chat.methods.contains("goals:start") {
              Text(mode.capitalized).tag(mode)
            }
          }
        }
        .pickerStyle(.menu)
      }
      .font(.subheadline)
      .disabled(!store.canNavigate)
      HStack(spacing: 4) {
        permissions
        TextField("Message Avi", text: Binding(
          get: { store.draft.text }, set: { store.send(.text($0)) }
        ), axis: .vertical)
        .lineLimit(1...5)
        .textFieldStyle(.roundedBorder)
        if store.recording != .idle || (store.selected?.audio == true && store.draft.audio == nil) {
          microphone
        }
        if chat.running {
          Button("Stop", systemImage: "stop.fill") { store.send(.stop) }
            .openCodeTapTarget()
            .disabled(!chat.methods.contains("chat:stop") || !store.canNavigate)
        } else {
          Button("Send", systemImage: "arrow.up") { store.send(.submit) }
            .openCodePrimaryButton()
            .openCodeTapTarget()
            .disabled(store.submission == nil)
        }
      }
      .labelStyle(.iconOnly)
      if store.draft.permission != "ask_for_approval" {
        Text(permissionLabel(store.draft.permission)).font(.caption)
      }
      if ["goal", "pursuit"].contains(store.draft.mode), store.draft.audio != nil {
        Text("Include a written goal with your audio.").font(.caption)
      }
    }
    .padding(.horizontal)
    .padding(.bottom, 6)
    .background(.bar)
    .disabled(store.busy)
  }

  private var permissions: some View {
    Menu {
      Picker("Permission", selection: Binding(get: { store.draft.permission }, set: { store.send(.permission($0)) })) {
        ForEach(AviDraft.permissions, id: \.self) { value in
          Text(permissionLabel(value)).tag(value)
        }
      }
    } label: {
      Label("Chat permission", systemImage: "plus")
        .openCodeTapTarget()
    }
    .accessibilityValue(permissionLabel(store.draft.permission))
  }

  private func permissionLabel(_ value: String) -> String {
    value.replacingOccurrences(of: "_", with: " ").capitalized
  }

  @ViewBuilder private var microphone: some View {
    switch store.recording {
    case .idle:
      Button("Record audio", systemImage: "mic") { store.send(.record) }
        .openCodeTapTarget()
    case .recording:
      Button("Attach recording", systemImage: "stop.circle.fill") { store.send(.finishRecording) }
        .openCodeTapTarget()
    default:
      ProgressView()
    }
  }
}

struct AviModelPicker: View {
  let store: StoreOf<AviFeature>
  @Environment(\.dismiss) private var dismiss
  @State private var advanced = false

  var body: some View {
    NavigationStack {
      Form {
        let levels = store.catalog.levels
        if !levels.isEmpty {
          Section("Model level") {
            let index = levels.firstIndex { $0.model == store.draft.model && $0.effort == store.draft.effort }
            Text(index.map { levels[$0].id } ?? "Custom")
            if levels.count > 1 {
              Slider(value: Binding(
                get: { Double(index ?? 0) },
                set: { value in
                  let level = levels[Int(value.rounded())]
                  store.send(.model(level.model, level.effort))
                }
              ), in: 0...Double(levels.count - 1), step: 1) {
                Text("Model level")
              }
              .accessibilityValue(index.map { levels[$0].id } ?? "Custom")
            }
            if index == nil {
              Button("Use \(levels[0].id)") { store.send(.model(levels[0].model, levels[0].effort)) }
            }
          }
        }
        Section {
          Text(store.selected?.label ?? "Select a model")
          if !store.draft.effort.isEmpty { Text(store.draft.effort).foregroundStyle(.secondary) }
          DisclosureGroup("Advanced", isExpanded: $advanced) {
            Picker("Provider / model", selection: Binding(
              get: { store.draft.model }, set: { store.send(.model($0, "")) }
            )) {
              if store.selected == nil { Text("Choose").tag(store.draft.model) }
              ForEach(store.catalog.models) { model in Text(model.label).tag(model.id) }
            }
            .pickerStyle(.navigationLink)
            Picker("Reasoning effort", selection: Binding(
              get: { store.draft.effort }, set: { store.send(.model(store.draft.model, $0)) }
            )) {
              Text("Default").tag("")
              ForEach(store.selected?.efforts ?? [], id: \.self) { value in Text(value).tag(value) }
            }
          }
        }
      }
      .navigationTitle("Model")
      .toolbar { Button("Done") { dismiss() } }
      .onAppear { if store.catalog.levels.isEmpty { advanced = true } }
    }
  }
}
