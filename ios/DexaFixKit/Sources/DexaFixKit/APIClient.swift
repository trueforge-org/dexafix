import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

public enum EstimatesReply: Sendable, Equatable {
    case notModified
    case modified(Estimates, etag: String?)
}

/// The DexaFix public API. Its description never shows the token.
public struct APIClient: Sendable, CustomStringConvertible, CustomReflectable {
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

    // MARK: estimates

    public func estimates(userID: Int64, etag: String? = nil) async throws -> EstimatesReply {
        var headers: [String: String] = [:]
        if let etag { headers["If-None-Match"] = etag }
        let (data, response) = try await send("GET", "/api/v1/users/\(userID)/estimates", headers: headers)
        if response.statusCode == 304 && etag != nil { return .notModified }
        try check(response, data, 200)
        return .modified(try decode(Estimates.self, data), etag: header("ETag", response))
    }

    // MARK: plumbing

    private func send(_ method: String, _ path: String, body: Data? = nil,
                      headers: [String: String] = [:], authenticated: Bool = true) async throws -> (Data, HTTPURLResponse) {
        guard let url = URL(string: server.origin + path) else { throw APIError.notDexaFix }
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

    private func header(_ name: String, _ response: HTTPURLResponse) -> String? {
        for (key, value) in response.allHeaderFields {
            if let key = key as? String, key.lowercased() == name.lowercased() {
                return value as? String
            }
        }
        return nil
    }
}
