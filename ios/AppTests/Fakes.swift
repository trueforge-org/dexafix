import DexaFixKit
import Foundation
@testable import DexaFix

/// A value behind a lock, for fakes used from several tasks.
final class Locked<Value>: @unchecked Sendable {
    private let lock = NSLock()
    private var value: Value

    init(_ value: Value) {
        self.value = value
    }

    func with<Result>(_ body: (inout Value) throws -> Result) rethrows -> Result {
        lock.lock()
        defer { lock.unlock() }
        return try body(&value)
    }
}

final class FakeCredentials: CredentialStore {
    let stored = Locked<Credentials?>(nil)

    func load() throws -> Credentials? { stored.with { $0 } }
    func save(_ credentials: Credentials) throws { stored.with { $0 = credentials } }
    func delete() throws { stored.with { $0 = nil } }
}

final class FakeBlob: BlobStore {
    private let data = Locked<Data?>(nil)

    func load() throws -> Data? { data.with { $0 } }
    func save(_ new: Data) throws { data.with { $0 = new } }
}

final class FakeHealth: HealthWriting {
    struct Contents {
        var samples: [String: ExportSample] = [:]
        var saves = 0
        var denied: Set<HealthType> = []
        /// Fails every write when set.
        var failure: HealthWriteError?
    }

    let contents = Locked(Contents())

    var isAvailable: Bool { true }
    func requestWriteAccess(_ types: Set<HealthType>) async throws {}
    func canWrite(_ type: HealthType) -> Bool { contents.with { !$0.denied.contains(type) } }

    func save(_ samples: [ExportSample]) async throws {
        try contents.with { state in
            if let failure = state.failure { throw failure }
            state.saves += 1
            for sample in samples { state.samples[sample.identifier] = sample }
        }
    }

    func delete(identifiers: [String], type: HealthType) async throws {
        try contents.with { state in
            if let failure = state.failure { throw failure }
            for identifier in identifiers { state.samples[identifier] = nil }
        }
    }

    func deleteAll(type: HealthType) async throws {
        try contents.with { state in
            if let failure = state.failure { throw failure }
            state.samples = state.samples.filter { $0.value.type != type }
        }
    }
}

/// A DexaFix server: what it answers can be changed during a test.
final class FakeServer: Transport {
    struct Settings {
        var days = #"[{"date":"2026-03-01T00:00:00Z","values":{"weight_kg":{"value":80,"origin":"measured"},"fat_ratio_pct":{"value":20,"origin":"measured"}}}]"#
        var etag = "\"1\""
        var unauthorised = false
        var requests: [String] = []
    }

    let settings = Locked(Settings())

    static let me = #"{"id":7,"username":"sam","timezone":"Europe/Amsterdam","weight_unit":"kg","scope":"app"}"#

    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let path = request.url?.path ?? ""
        let method = request.httpMethod ?? "GET"
        let match = request.value(forHTTPHeaderField: "If-None-Match")
        let answer: (Int, String, [String: String]) = settings.with { server -> (Int, String, [String: String]) in
            server.requests.append("\(method) \(path)")
            if server.unauthorised { return (401, "{}", [:]) }
            switch (method, path) {
            case ("GET", "/api/v1/info"):
                return (200, #"{"product":"dexafix","api":1,"features":["app-sign-in"]}"#, [:])
            case ("POST", "/api/v1/app/token"):
                return (200, "{\"token\":\"dxf_test\",\"expires_at\":\"2027-01-01T00:00:00Z\",\"user\":\(FakeServer.me)}", [:])
            case ("DELETE", "/api/v1/app/token"):
                return (204, "", [:])
            case ("GET", "/api/v1/me"):
                return (200, FakeServer.me, [:])
            case ("GET", "/api/v1/users/7/estimates"):
                if match == server.etag { return (304, "", [:]) }
                return (200, "{\"days\":\(server.days)}", ["ETag": server.etag])
            default:
                return (404, "{}", [:])
            }
        }
        guard let url = request.url,
              let response = HTTPURLResponse(url: url, statusCode: answer.0, httpVersion: "HTTP/1.1", headerFields: answer.2)
        else { throw URLError(.badURL) }
        return (Data(answer.1.utf8), response)
    }
}

/// Answers the sign-in page with a code, or refuses.
@MainActor
final class FakeAuthenticator: WebAuthenticating {
    var refuse = false
    var wrongState = false

    func authenticate(url: URL, callbackScheme: String) async throws -> URL {
        let state = URLComponents(url: url, resolvingAgainstBaseURL: false)?
            .queryItems?.first { $0.name == "state" }?.value ?? ""
        let used = wrongState ? "other" : state
        let query = refuse ? "error=access_denied" : "code=abc"
        guard let answer = URL(string: "\(callbackScheme)://signed-in?\(query)&state=\(used)") else {
            throw SignInError.failed
        }
        return answer
    }
}

func signedIn() throws -> Credentials {
    let user = try DexaJSON.decoder().decode(Me.self, from: Data(FakeServer.me.utf8))
    return Credentials(server: "https://dexa.example", token: "dxf_test", expiresAt: nil, user: user)
}
