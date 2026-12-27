import Foundation
import XCTest
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
@testable import DexaFixKit

struct Stub: Sendable {
    var status = 200
    var body = "{}"
    var headers: [String: String] = [:]
    /// An NSURLError code to fail with.
    var failure: Int?
}

/// Answers with the stubs in order and remembers the requests.
final class MockTransport: Transport, @unchecked Sendable {
    private let lock = NSLock()
    private var stubs: [Stub]
    private var seen: [URLRequest] = []

    init(_ stubs: [Stub]) {
        self.stubs = stubs
    }

    var requests: [URLRequest] {
        lock.lock()
        defer { lock.unlock() }
        return seen
    }

    private func next(_ request: URLRequest) -> Stub {
        lock.lock()
        defer { lock.unlock() }
        seen.append(request)
        return stubs.isEmpty ? Stub(status: 599) : stubs.removeFirst()
    }

    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let stub = next(request)
        if let raw = stub.failure {
            // The initialiser is optional on Linux and not on Apple's systems.
            let code: URLError.Code? = URLError.Code(rawValue: raw)
            throw URLError(code ?? .unknown)
        }
        guard let url = request.url,
              let response = HTTPURLResponse(url: url, statusCode: stub.status, httpVersion: "HTTP/1.1",
                                             headerFields: stub.headers)
        else { throw URLError(.badURL) }
        return (Data(stub.body.utf8), response)
    }
}

let testToken = "dxf_secret_for_tests"

func testServer() throws -> ServerAddress {
    try ServerAddress("https://dexa.example")
}

func client(_ transport: MockTransport, token: String? = testToken) throws -> APIClient {
    APIClient(server: try testServer(), token: token, transport: transport)
}

func date(_ text: String) -> Date {
    RFC3339.date(from: text)!
}

func assertFails<T>(_ expected: APIError, file: StaticString = #filePath, line: UInt = #line,
                    _ body: () async throws -> T) async {
    do {
        _ = try await body()
        XCTFail("no error", file: file, line: line)
    } catch let error as APIError {
        XCTAssertEqual(error, expected, file: file, line: line)
    } catch {
        XCTFail("unexpected error \(error)", file: file, line: line)
    }
}
