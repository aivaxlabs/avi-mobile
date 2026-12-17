import ComposableArchitecture
import SwiftUI
import UIKit
import XCTest
@testable import OpenCode

nonisolated final class AviSurfaceTests: XCTestCase {
  @MainActor
  func testConnectedScreens() async throws {
    var state = AviFeature.State()
    state.connected = true
    state.methods = ["server:info", "sidebar:status", "conversations:create"]
    state.groups = [
      .init(title: "Bots", path: "", bots: true, items: [.init(id: "bot", title: "Release reviewer")]),
      .init(title: "Mobile", path: "/mobile", bots: false, items: [.init(id: "release", title: "Release checks")])
    ]
    try await capture("sidebar", AviView(store: fixture(state)))

    state.page = .server
    state.server = AviServer(
      activeProfileId: "work",
      profiles: [.init(id: "work", name: "Work", running: true)],
      mcpServers: [.init(name: "Documentation", status: "Connected", enabled: true, toolCount: 4)],
      skills: [.init(name: "Review", scope: "Global", userInvocable: true)]
    )
    try await capture("server", AviView(store: fixture(state)))

    let answer = """
      **Release checks** · 18 of 20 passed.

      ::avi-chart{type="bar" data='[{"label":"Passed","value":18},{"label":"Pending","value":2}]'}

      ::callout[Review the pending checks before shipping.]{kind="warning"}
      """
    let chat = AviChat(
      id: "release", title: "Release checks", parent: "", sides: [],
      methods: ["chat:send", "goals:start", "side-chats:create"],
      messages: [
        .init(id: "question", role: "user", text: "Are we ready to ship?"),
        .init(id: "answer", role: "assistant", text: answer)
      ],
      running: false, model: "voice", effort: "high", mode: "plan", permission: "read_only"
    )
    state.page = .chat
    state.chat = chat
    state.catalog = AviCatalog(
      models: [.init(id: "voice", label: "Example / Voice", efforts: ["low", "high"], audio: true)],
      levels: [
        .init(id: "Quick", model: "voice", effort: "low"),
        .init(id: "Thorough", model: "voice", effort: "high")
      ],
      model: "voice"
    )
    state.draft.hydrate(chat, catalog: state.catalog)
    state.draft.text = "Check the two pending items."
    let store = fixture(state)
    XCTAssertEqual(store.submission?.permission, "read_only")
    XCTAssertEqual(store.submission?.effort, "high")
    try await capture("chat", AviView(store: store))
    try await capture("levels", AviModelPicker(store: fixture(state)))
    state.catalog.levels = []
    try await capture("advanced", AviModelPicker(store: fixture(state)))
  }

  @MainActor
  private func fixture(_ state: AviFeature.State) -> StoreOf<AviFeature> {
    Store(initialState: state) { AviFeature() } withDependencies: {
      $0.aviServices = AviServices()
    }
  }

  @MainActor
  private func capture(_ name: String, _ view: some View) async throws {
    let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
    let window = UIWindow(windowScene: scene)
    defer {
      window.isHidden = true
      window.rootViewController = nil
    }
    window.frame = CGRect(x: 0, y: 0, width: 390, height: 844)
    window.rootViewController = UIHostingController(rootView: view)
    window.isHidden = false
    window.layoutIfNeeded()
    // 2026-12-17: Give the transcript's asynchronous directive parser and the picker disclosure
    // a rendering interval. Successful capture is not a claim about their visual appearance.
    try await Task.sleep(for: .milliseconds(500))
    window.layoutIfNeeded()
    let data = UIGraphicsImageRenderer(size: window.bounds.size).pngData { _ in
      XCTAssertTrue(window.drawHierarchy(in: window.bounds, afterScreenUpdates: true))
    }
    XCTAssertFalse(data.isEmpty)
    let attachment = XCTAttachment(data: data, uniformTypeIdentifier: "public.png")
    attachment.name = "avi-\(name).png"
    attachment.lifetime = .keepAlways
    add(attachment)
  }
}
