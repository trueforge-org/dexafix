import DexaFixKit
import Foundation
import Security

/// The sign-in: the server, the token and who it belongs to. Its description never shows the token.
struct Credentials: Codable, Equatable, Sendable, CustomStringConvertible, CustomReflectable {
    var server: String
    var token: String
    var expiresAt: Date?
    var user: Me

    var description: String { "Credentials(\(server), user \(user.id))" }
    var customMirror: Mirror { Mirror(self, children: ["server": server]) }
}

protocol CredentialStore: Sendable {
    /// Nil when signed out. Throws when the sign-in exists but cannot be read now.
    func load() throws -> Credentials?
    func save(_ credentials: Credentials) throws
    func delete() throws
}

struct KeychainError: Error {
    let status: OSStatus
}

/// The Keychain: this device only, readable after the first unlock so that background sync works.
struct KeychainCredentialStore: CredentialStore {
    let service: String

    private var query: [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: "session",
            kSecAttrSynchronizable as String: false,
        ]
    }

    func load() throws -> Credentials? {
        var search = query
        search[kSecReturnData as String] = true
        search[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: CFTypeRef?
        let status = SecItemCopyMatching(search as CFDictionary, &result)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = result as? Data else { throw KeychainError(status: status) }
        return try DexaJSON.decoder().decode(Credentials.self, from: data)
    }

    func save(_ credentials: Credentials) throws {
        let data = try DexaJSON.encoder().encode(credentials)
        let attributes: [String: Any] = [
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        ]
        var status = SecItemUpdate(query as CFDictionary, attributes as CFDictionary)
        if status == errSecItemNotFound {
            status = SecItemAdd(query.merging(attributes) { _, new in new } as CFDictionary, nil)
        }
        if status != errSecSuccess { throw KeychainError(status: status) }
    }

    func delete() throws {
        let status = SecItemDelete(query as CFDictionary)
        if status != errSecSuccess && status != errSecItemNotFound { throw KeychainError(status: status) }
    }
}

/// One small file.
protocol BlobStore: Sendable {
    /// Nil when nothing was stored yet.
    func load() throws -> Data?
    func save(_ data: Data) throws
}

/// A file in Application Support: protected until the first unlock and left out of backups.
struct FileBlobStore: BlobStore {
    let url: URL

    init(name: String) {
        url = URL.applicationSupportDirectory.appending(path: name)
    }

    func load() throws -> Data? {
        if !FileManager.default.fileExists(atPath: url.path) { return nil }
        return try Data(contentsOf: url)
    }

    func save(_ data: Data) throws {
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try data.write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        // An atomic write makes a new file, so this is set every time.
        var file = url
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try file.setResourceValues(values)
    }
}

/// What the sync keeps between runs.
struct SyncState: Codable, Equatable, Sendable {
    /// Server, and user, the estimates belong to.
    var account = ""
    var export = ExportState()
    var etag: String?
    var estimates: Estimates?
    var lastSync: Date?
    var lastResult: SyncResult?
}

extension BlobStore {
    /// A file that cannot be read now throws; one with unreadable contents counts as empty. Sync
    /// versions follow the clock, so samples are still replaced after that.
    func loadState() throws -> SyncState {
        guard let data = try load() else { return SyncState() }
        return (try? DexaJSON.decoder().decode(SyncState.self, from: data)) ?? SyncState()
    }

    func saveState(_ state: SyncState) throws {
        try save(try DexaJSON.encoder().encode(state))
    }

    /// The kinds the person switched on. None when unknown, so that nothing is written by mistake.
    func loadSwitches() -> Set<HealthType> {
        guard let data = try? load() else { return [] }
        return (try? DexaJSON.decoder().decode(Set<HealthType>.self, from: data)) ?? []
    }

    func saveSwitches(_ types: Set<HealthType>) throws {
        try save(try DexaJSON.encoder().encode(types))
    }
}
