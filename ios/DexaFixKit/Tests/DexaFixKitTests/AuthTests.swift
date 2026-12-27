import Foundation
import XCTest
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
@testable import DexaFixKit

final class ServerAddressTests: XCTestCase {
    func testNormalises() throws {
        XCTAssertEqual(try ServerAddress("  Dexa.Example ").origin, "https://dexa.example")
        XCTAssertEqual(try ServerAddress("HTTPS://dexa.example:443/").origin, "https://dexa.example")
        XCTAssertEqual(try ServerAddress("dexa.example:8443").origin, "https://dexa.example:8443")
        XCTAssertEqual(try ServerAddress("http://localhost:8080").origin, "http://localhost:8080")
        XCTAssertEqual(try ServerAddress("http://127.0.0.1").origin, "http://127.0.0.1")
        XCTAssertEqual(try ServerAddress("http://[::1]:8080").origin, "http://[::1]:8080")
    }

    func testRefuses() {
        let cases: [(String, ServerAddress.ParseError)] = [
            ("", .empty),
            ("http://dexa.example", .insecure),
            ("http://127.example.com", .insecure),
            ("ftp://dexa.example", .invalid),
            ("https://user:pw@dexa.example", .credentials),
            ("https://dexa.example/app", .pathOrQuery),
            ("https://dexa.example?x=1", .pathOrQuery),
            ("https://dexa.example/#a", .pathOrQuery),
            ("https://", .invalid),
            ("https://dexa example", .invalid),
            ("https://dexa.example:99999", .invalid),
        ]
        for (text, expected) in cases {
            XCTAssertThrowsError(try ServerAddress(text), text) { error in
                XCTAssertEqual(error as? ServerAddress.ParseError, expected, text)
            }
        }
    }
}

final class SHA256Tests: XCTestCase {
    private func hex(_ data: Data) -> String {
        data.map { String(format: "%02x", $0) }.joined()
    }

    func testVectors() {
        let cases = [
            ("", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"),
            ("abc", "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"),
            ("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq",
             "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1"),
            (String(repeating: "a", count: 1_000_000),
             "cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0"),
        ]
        for (input, expected) in cases {
            XCTAssertEqual(hex(PortableSHA256.hash(Data(input.utf8))), expected)
            XCTAssertEqual(hex(sha256Digest(Data(input.utf8))), expected)
        }
    }
}

/// The delegate answers before it returns, so no lock is needed.
private final class Answer: @unchecked Sendable {
    var calls = 0
    var request: URLRequest?
}

final class AuthFlowTests: XCTestCase {
    func testPKCEExampleOfRFC7636() {
        let pkce = PKCE(verifier: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
        XCTAssertEqual(pkce.challenge, "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
    }

    func testRandomValues() {
        let a = PKCE()
        XCTAssertEqual(a.verifier.count, 43)
        XCTAssertEqual(a.challenge.count, 43)
        XCTAssertNotEqual(a, PKCE())
        XCTAssertEqual(AppLinks.newState().count, 32)
    }

    func testLinks() throws {
        let server = try testServer()
        XCTAssertEqual(
            AppLinks.authorizeURL(server: server, challenge: "c", state: "s", device: "Sam's phone\n& co")?.absoluteString,
            "https://dexa.example/app/authorize?challenge=c&state=s&device=Sam%27s%20phone%26%20co")
        XCTAssertEqual(AppLinks.scalesURL(server: server, challenge: "c")?.absoluteString,
                       "https://dexa.example/app/scales?challenge=c")
        XCTAssertEqual(AppLinks.cleanDeviceName("\t"), "iPhone")
        XCTAssertEqual(AppLinks.cleanDeviceName(String(repeating: "x", count: 99)).count, 64)
    }

    private func parse(_ text: String, state: String? = "st") throws -> AppCallback {
        try AppCallback.parse(URL(string: text)!, expectedState: state, server: try testServer())
    }

    private func assertRefused(_ text: String, _ expected: AppCallback.ParseError, state: String? = "st",
                               line: UInt = #line) {
        XCTAssertThrowsError(try parse(text, state: state), line: line) { error in
            XCTAssertEqual(error as? AppCallback.ParseError, expected, line: line)
        }
    }

    func testSignedIn() throws {
        XCTAssertEqual(try parse("dexafix://signed-in?code=abc&state=st"), .signedIn(code: "abc"))
        XCTAssertEqual(try parse("dexafix://signed-in?error=access_denied&state=st"), .signInRefused)
    }

    func testRefusedCallbacks() {
        assertRefused("dexafix://signed-in?code=abc&state=other", .wrongState)
        assertRefused("dexafix://signed-in?code=abc", .wrongState)
        assertRefused("dexafix://signed-in?code=abc&state=st", .wrongState, state: nil)
        assertRefused("dexafix://signed-in?error=access_denied&state=x", .wrongState)
        assertRefused("dexafix://signed-in?state=st", .unknown)
        assertRefused("dexafix://signed-in?code=a&code=b&state=st", .unknown)
        assertRefused("dexafix://signed-in?error=other&state=st", .unknown)
        assertRefused("https://signed-in?code=abc&state=st", .unknown)
        assertRefused("dexafix://other?code=abc&state=st", .unknown)
        assertRefused("dexafix://signed-in/x?code=abc&state=st", .unknown)
        assertRefused("dexafix://pair", .invalidInvitation)
    }

    private func pairURL(_ json: String) -> String {
        "dexafix://pair?invitation=" + URLText.encode(json)
    }

    func testPair() throws {
        let json = #"{"version":1,"server":"https://dexa.example","token":"t+/=","expiresAt":1790000000,"type":"dexafix"}"#
        guard case .pair(let invitation) = try parse(pairURL(json)) else { return XCTFail("not a pair") }
        XCTAssertEqual(invitation.json, json)
        XCTAssertEqual(invitation.expiresAt, 1_790_000_000)

        assertRefused(pairURL(#"{"version":1,"server":"https://evil.example","token":"t","type":"dexafix"}"#), .wrongServer)
        assertRefused(pairURL(#"{"version":2,"server":"https://dexa.example","token":"t","type":"dexafix"}"#), .invalidInvitation)
        assertRefused(pairURL(#"{"version":1,"server":"https://dexa.example","token":"t"}"#), .invalidInvitation)
        assertRefused(pairURL("nonsense"), .invalidInvitation)
    }

    func testRedirectsAreRefused() throws {
        let url = URL(string: "https://dexa.example/")!
        let session = URLSession(configuration: .ephemeral)
        defer { session.invalidateAndCancel() }
        let task = session.dataTask(with: url)
        let response = HTTPURLResponse(url: url, statusCode: 302, httpVersion: nil, headerFields: nil)!
        let delegate: any URLSessionTaskDelegate = RefuseRedirects()
        let answer = Answer()
        let handler: @Sendable (URLRequest?) -> Void = { request in
            answer.calls += 1
            answer.request = request
        }
        let next = URLRequest(url: URL(string: "https://evil.example/")!)
        #if canImport(FoundationNetworking)
        delegate.urlSession(session, task: task, willPerformHTTPRedirection: response, newRequest: next,
                            completionHandler: handler)
        #else
        delegate.urlSession?(session, task: task, willPerformHTTPRedirection: response, newRequest: next,
                             completionHandler: handler)
        #endif
        XCTAssertEqual(answer.calls, 1)
        XCTAssertNil(answer.request)
    }
}
