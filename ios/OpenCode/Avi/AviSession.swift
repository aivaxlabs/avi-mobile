import Avi
import ComposableArchitecture
import Foundation

nonisolated enum AviLogin: Sendable, Equatable {
  case saved
  case pair(AviPairing)
  case manual(origin: String, key: String)
}

// 2026-12-17: the Go API permits Close concurrently to interrupt Execute. All
// Execute calls remain serialized by AviSession, including pairing and discovery.
private nonisolated final class AviHandle: @unchecked Sendable {
  let client = AviNewClient()
  func close() { client?.close() }
}

actor AviSession {
  private nonisolated struct Credential: Codable, Sendable {
    let origin, token: String
  }

  private let keychain: KeychainStorage
  private let account = "avi-session"
  private var handle: AviHandle?

  init(keychain: KeychainStorage = .deviceOnly(service: "ai.opencode.mobilecode.avi", accessGroup: nil)) {
    self.keychain = keychain
  }

  private var saved: Credential? {
    guard let data = keychain.data(for: account) else { return nil }
    return try? JSONDecoder().decode(Credential.self, from: data)
  }

  func savedOrigin() -> String? { saved?.origin }

  func close(forget: Bool) -> Bool {
    handle?.close()
    handle = nil
    guard forget else { return true }
    keychain.remove(account)
    return keychain.data(for: account) == nil
  }

  func login(_ login: AviLogin) async -> AviReply {
    handle?.close()
    let next = AviHandle()
    handle = next
    return await withTaskCancellationHandler {
      authenticate(login, using: next)
    } onCancel: {
      next.close()
    }
  }

  private func authenticate(_ login: AviLogin, using handle: AviHandle) -> AviReply {
    do {
      let credential: Credential
      switch login {
      case .saved:
        guard let saved else { return AviReply(error: "Pair this device again.") }
        credential = saved
      case let .manual(origin, key):
        credential = Credential(origin: origin, token: key)
      case let .pair(pairing):
        let qr = String(decoding: try JSONEncoder().encode(pairing), as: UTF8.self)
        let data = try execute(["op": "pair", "qr": qr], using: handle)
        let result = try JSONDecoder().decode(AviReply.self, from: data)
        if result.error != nil { return result }
        credential = try JSONDecoder().decode(Credential.self, from: data)
        guard credential.origin == pairing.origin || credential.origin + "/" == pairing.origin else { return AviReply(error: "Unexpected pairing origin.") }
        try persist(credential)
      }
      guard AviPairing.validOrigin(credential.origin), !credential.token.isEmpty else {
        return AviReply(error: "Enter an HTTPS origin and API key.")
      }
      let data = try execute([
        "op": "connect", "origin": credential.origin, "token": credential.token
      ], using: handle)
      var reply = try JSONDecoder().decode(AviReply.self, from: data)
      reply.origin = credential.origin
      if reply.error == nil, case .manual = login { try persist(credential) }
      return reply
    } catch StorageError.writeFailed {
      return AviReply(error: "Couldn’t save the Avi credential in Keychain.")
    } catch {
      return AviReply(error: "Couldn’t connect to Avi Desktop.")
    }
  }

  private enum StorageError: Error { case writeFailed }

  private func persist(_ credential: Credential) throws {
    try Task.checkCancellation()
    let data = try JSONEncoder().encode(credential)
    keychain.set(data, for: account)
    guard keychain.data(for: account) == data else { throw StorageError.writeFailed }
  }

  private func execute(_ request: some Encodable, using handle: AviHandle) throws -> Data {
    try Task.checkCancellation()
    guard let client = handle.client else { throw CancellationError() }
    let json = String(decoding: try JSONEncoder().encode(request), as: UTF8.self)
    let response = client.execute(json)
    return Data(response.utf8)
  }

  func run(_ request: AviRequest) async -> AviReply {
    guard let handle else { return AviReply(error: "Reconnect to Avi Desktop.") }
    return await withTaskCancellationHandler {
      do {
        let data = try execute(request, using: handle)
        return try JSONDecoder().decode(AviReply.self, from: data)
      } catch {
        return AviReply(error: "Unexpected Avi reply. Check the conversation before retrying.")
      }
    } onCancel: {
      handle.close()
    }
  }
}
