import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// The window of a list call. `before` is the cursor of the previous page.
public struct ListQuery: Sendable, Equatable {
    public var limit: Int?
    public var before: String?
    public var since: Date?
    public var until: Date?

    public init(limit: Int? = nil, before: String? = nil, since: Date? = nil, until: Date? = nil) {
        self.limit = limit
        self.before = before
        self.since = since
        self.until = until
    }

    var items: [(String, String)] {
        var out: [(String, String)] = []
        if let limit { out.append(("limit", String(limit))) }
        if let before { out.append(("before", before)) }
        if let since { out.append(("since", RFC3339.string(from: since))) }
        if let until { out.append(("until", RFC3339.string(from: until))) }
        return out
    }
}

public struct Page<Item: Sendable>: Sendable {
    public let items: [Item]
    /// Nil on the last page.
    public let next: String?
}

public enum EstimatesReply: Sendable, Equatable {
    case notModified
    case modified(Estimates, etag: String?)
}

/// The DexaFix public API. Its description never shows the token.
public struct APIClient: Sendable, CustomStringConvertible, CustomReflectable {
    public static let maxBatch = 500

    public let server: ServerAddress
    private let token: String?
    private let transport: any Transport

    public init(server: ServerAddress, token: String? = nil, transport: any Transport = URLSessionTransport()) {
        self.server = server
        self.token = token
        self.transport = transport
    }

    public var description: String { "APIClient(\(server.origin))" }
    public var customMirror: Mirror { Mirror(self, children: ["server": server.origin]) }

    /// The same client with a token.
    public func signedIn(token: String) -> APIClient {
        APIClient(server: server, token: token, transport: transport)
    }

    // MARK: sign-in

    /// Whether the address is a DexaFix server. Sends no token.
    public func info() async throws -> ServerInfo {
        let (data, response) = try await send("GET", "/api/v1/info", authenticated: false)
        let status = response.statusCode
        if status == 429 { throw APIError.tooManyRequests }
        if status >= 500 { throw APIError.serverUnavailable }
        guard status == 200, let info = try? DexaJSON.decoder().decode(ServerInfo.self, from: data),
              info.product == "dexafix", info.api >= 1
        else { throw APIError.notDexaFix }
        return info
    }

    public func exchange(code: String, verifier: String) async throws -> TokenResponse {
        let body = try encode(["code": code, "verifier": verifier])
        let (data, response) = try await send("POST", "/api/v1/app/token", body: body, authenticated: false)
        try check(response, data, 200)
        return try decode(TokenResponse.self, data)
    }

    /// Deletes the token in use.
    public func signOut() async throws {
        let (data, response) = try await send("DELETE", "/api/v1/app/token")
        try check(response, data, 204)
    }

    public func me() async throws -> Me {
        try await get(Me.self, "/api/v1/me")
    }

    // MARK: lists

    public func scans(userID: Int64, query: ListQuery = ListQuery()) async throws -> Page<DexaScan> {
        try await page(DexaScan.self, path(userID, "dexa-scans"), query.items)
    }

    public func readings(userID: Int64, query: ListQuery = ListQuery()) async throws -> Page<ScaleReading> {
        try await page(ScaleReading.self, path(userID, "scale-readings"), query.items)
    }

    /// `kind` is nil, "scale", "blood_pressure", "temperature" or "other".
    public func measurements(userID: Int64, kind: String? = nil, query: ListQuery = ListQuery()) async throws -> Page<ServerMeasurement> {
        var items = query.items
        if let kind { items.append(("kind", kind)) }
        return try await page(ServerMeasurement.self, path(userID, "measurements"), items)
    }

    public func allScans(userID: Int64, query: ListQuery = ListQuery()) async throws -> [DexaScan] {
        try await all(query) { try await self.scans(userID: userID, query: $0) }
    }

    public func allReadings(userID: Int64, query: ListQuery = ListQuery()) async throws -> [ScaleReading] {
        try await all(query) { try await self.readings(userID: userID, query: $0) }
    }

    public func allMeasurements(userID: Int64, kind: String? = nil, query: ListQuery = ListQuery()) async throws -> [ServerMeasurement] {
        try await all(query) { try await self.measurements(userID: userID, kind: kind, query: $0) }
    }

    // MARK: writes

    public func addScan(userID: Int64, _ scan: DexaScan) async throws -> DexaScan {
        var fresh = scan
        fresh.id = nil
        fresh.userID = nil
        let body = try encode(fresh)
        let (data, response) = try await send("POST", path(userID, "dexa-scans"), body: body)
        try check(response, data, 201)
        return try decode(DexaScan.self, data)
    }

    /// Sends readings in batches of at most `maxBatch`; returns how many the server stored. A failure
    /// leaves the earlier batches stored (sending them again makes no duplicates with an external id).
    @discardableResult
    public func addReadings(userID: Int64, _ readings: [NewReading]) async throws -> Int {
        struct Upserted: Decodable { let upserted: Int }
        var total = 0
        var start = 0
        while start < readings.count {
            let end = min(start + APIClient.maxBatch, readings.count)
            let body = try encode(Array(readings[start..<end]))
            let (data, response) = try await send("POST", path(userID, "scale-readings"), body: body)
            try check(response, data, 200)
            total += try decode(Upserted.self, data).upserted
            start = end
        }
        return total
    }

    /// Only readings with source applehealth can be deleted.
    public func deleteReading(userID: Int64, readingID: Int64) async throws {
        let (data, response) = try await send("DELETE", path(userID, "scale-readings") + "/\(readingID)")
        try check(response, data, 204)
    }

    // MARK: settings and estimates

    public func settings(userID: Int64) async throws -> UserSettings {
        try await get(UserSettings.self, path(userID, "settings"))
    }

    public func updateSettings(userID: Int64, _ settings: UserSettings) async throws -> UserSettings {
        let body = try encode(settings)
        let (data, response) = try await send("PUT", path(userID, "settings"), body: body)
        try check(response, data, 200)
        return try decode(UserSettings.self, data)
    }

    public func estimates(userID: Int64, etag: String? = nil) async throws -> EstimatesReply {
        var headers: [String: String] = [:]
        if let etag { headers["If-None-Match"] = etag }
        let (data, response) = try await send("GET", path(userID, "estimates"), headers: headers)
        if response.statusCode == 304 && etag != nil { return .notModified }
        try check(response, data, 200)
        return .modified(try decode(Estimates.self, data), etag: header("ETag", response))
    }

    // MARK: plumbing

    private func path(_ userID: Int64, _ name: String) -> String {
        "/api/v1/users/\(userID)/\(name)"
    }

    private func send(_ method: String, _ path: String, query: [(String, String)] = [], body: Data? = nil,
                      headers: [String: String] = [:], authenticated: Bool = true) async throws -> (Data, HTTPURLResponse) {
        guard let url = URL(string: server.origin + path + URLText.query(query)) else { throw APIError.notDexaFix }
        var request = URLRequest(url: url)
        request.httpMethod = method
        request.cachePolicy = .reloadIgnoringLocalCacheData
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if let body {
            request.httpBody = body
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        for (name, value) in headers { request.setValue(value, forHTTPHeaderField: name) }
        if authenticated {
            guard let token else { throw APIError.signedOut }
            request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        do {
            return try await transport.send(request)
        } catch {
            throw APIError.transport(error)
        }
    }

    private func check(_ response: HTTPURLResponse, _ data: Data, _ expected: Int) throws {
        let status = response.statusCode
        if status == expected { return }
        if status >= 200 && status < 300 { throw APIError.decoding }
        throw APIError.from(status: status, body: data)
    }

    private func encode<T: Encodable>(_ value: T) throws -> Data {
        try DexaJSON.encoder().encode(value)
    }

    private func decode<T: Decodable>(_ type: T.Type, _ data: Data) throws -> T {
        do {
            return try DexaJSON.decoder().decode(type, from: data)
        } catch {
            throw APIError.decoding
        }
    }

    private func get<T: Decodable>(_ type: T.Type, _ path: String) async throws -> T {
        let (data, response) = try await send("GET", path)
        try check(response, data, 200)
        return try decode(type, data)
    }

    private func page<T: Decodable & Sendable>(_ type: T.Type, _ path: String, _ query: [(String, String)]) async throws -> Page<T> {
        let (data, response) = try await send("GET", path, query: query)
        try check(response, data, 200)
        let items = try decode([T].self, data)
        let next = header("X-Next-Cursor", response)
        return Page(items: items, next: next?.isEmpty == true ? nil : next)
    }

    private func all<T: Sendable>(_ query: ListQuery, _ fetch: (ListQuery) async throws -> Page<T>) async throws -> [T] {
        var current = query
        var out: [T] = []
        var seen = Set<String>()
        while true {
            let page = try await fetch(current)
            out.append(contentsOf: page.items)
            guard let next = page.next else { return out }
            if !seen.insert(next).inserted { throw APIError.decoding }
            current.before = next
        }
    }

    private func header(_ name: String, _ response: HTTPURLResponse) -> String? {
        for (key, value) in response.allHeaderFields {
            if let key = key as? String, key.lowercased() == name.lowercased() {
                return value as? String
            }
        }
        return nil
    }
}
