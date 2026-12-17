import Foundation

nonisolated struct AviCatalog: Decodable, Equatable, Sendable {
  struct Model: Decodable, Equatable, Identifiable, Sendable {
    let id, label: String
    let efforts: [String]
    let audio: Bool
  }

  struct Level: Decodable, Equatable, Identifiable, Sendable {
    let id, model, effort: String
  }

  var models: [Model] = []
  var levels: [Level] = []
  var model = ""
}

nonisolated struct AviThread: Decodable, Equatable, Identifiable, Sendable {
  let id, title: String
}

nonisolated struct AviGroup: Decodable, Equatable, Sendable {
  let title, path: String
  let bots: Bool
  let items: [AviThread]
}

nonisolated struct AviChat: Decodable, Equatable, Sendable {
  struct Message: Decodable, Equatable, Identifiable, Sendable {
    let id, role, text: String
  }

  let id, title, parent: String
  let sides: [AviThread]
  var methods: [String]
  let messages: [Message]
  let running: Bool
  let model, effort, mode, permission: String
}

nonisolated struct AviServer: Decodable, Equatable, Sendable {
  struct Profile: Decodable, Equatable, Identifiable, Sendable {
    let id, name: String
    let running: Bool
  }

  struct MCP: Decodable, Equatable, Sendable {
    let name, status: String
    let enabled: Bool
    let toolCount: Int
  }

  struct Skill: Decodable, Equatable, Sendable {
    let name, scope: String
    let userInvocable: Bool
  }

  let activeProfileId: String
  let profiles: [Profile]
  let mcpServers: [MCP]
  let skills: [Skill]
}

nonisolated struct AviReply: Decodable, Equatable, Sendable {
  struct Notice: Decodable, Equatable, Sendable {
    let id, kind: String
  }

  var error: String?
  var origin: String?
  var methods: [String]?
  var catalog: AviCatalog?
  var groups: [AviGroup]?
  var chat: AviChat?
  var server: AviServer?
  var notifications: [Notice]?
}

nonisolated struct AviPairing: Codable, Equatable, Sendable {
  let type, origin, code: String
  let version: Int

  static func parse(_ raw: String) -> Self? {
    guard raw.utf8.count <= 4096,
          let pairing = try? JSONDecoder().decode(Self.self, from: Data(raw.utf8)),
          pairing.type == "avi-app", pairing.version == 1,
          pairing.code.wholeMatch(of: /[a-zA-Z0-9_-]{32}/) != nil,
          validOrigin(pairing.origin) else { return nil }
    return pairing
  }

  static func validOrigin(_ origin: String) -> Bool {
    guard origin.range(of: #"\Ahttps://[A-Za-z0-9.-]+(?::[0-9]+)?/?\z"#, options: .regularExpression) != nil,
          let url = URLComponents(string: origin), let host = url.host, !host.isEmpty else { return false }
    return (1...65535).contains(url.port ?? 443)
  }
}

nonisolated enum AviOperation: String, Sendable, Encodable {
  case connect, server, refresh, open, create, tick, send, side, stop
}

nonisolated struct AviRequest: Encodable, Equatable, Sendable {
  let op: AviOperation
  var id: String?
  var path: String?
  var text: String?
  var model: String?
  var effort: String?
  var mode: String?
  var permission: String?
  var audio: Data?
}

nonisolated struct AviDraft: Equatable, Sendable {
  static let modes = ["chat", "plan", "ultra", "goal", "pursuit"]
  static let permissions = ["read_only", "ask_for_approval", "approve_for_me", "full_access"]
  var text = ""
  var model = ""
  var effort = ""
  var mode = "chat"
  var permission = "ask_for_approval"
  var audio: Data?

  mutating func hydrate(_ chat: AviChat, catalog: AviCatalog) {
    model = chat.model.isEmpty ? catalog.model : chat.model
    effort = chat.effort
    mode = Self.modes.contains(chat.mode) ? chat.mode : "chat"
    permission = Self.permissions.contains(chat.permission) ? chat.permission : "ask_for_approval"
  }

  func submission(chat: AviChat, catalog: AviCatalog) -> AviRequest? {
    let hasText = !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    let goal = mode == "goal" || mode == "pursuit"
    guard chat.methods.contains("chat:send"), !chat.running,
          !goal || (hasText && chat.methods.contains("goals:start")),
          let selected = catalog.models.first(where: { $0.id == model }),
          effort.isEmpty || selected.efforts.contains(effort),
          hasText || audio != nil, audio == nil || selected.audio,
          Self.modes.contains(mode), Self.permissions.contains(permission) else { return nil }
    return AviRequest(
      op: .send, id: chat.id, text: text, model: model, effort: effort,
      mode: mode, permission: permission, audio: audio
    )
  }
}
