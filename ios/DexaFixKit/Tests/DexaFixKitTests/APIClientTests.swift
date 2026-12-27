import Foundation
import XCTest
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
@testable import DexaFixKit

final class APIClientTests: XCTestCase {
    private let reading = #"{"id":1,"user_id":2,"measured_at":"2026-03-01T07:00:00.123456789+01:00","source":"manual","new":true}"#

    func testErrorMapping() async throws {
        let cases: [(Stub, APIError)] = [
            (Stub(status: 401, body: #"{"error":"x"}"#), .signedOut),
            (Stub(status: 403), .forbidden),
            (Stub(status: 404), .notFound),
            (Stub(status: 400, body: #"{"error":"item 0: bad"}"#), .invalid("item 0: bad")),
            (Stub(status: 409, body: "?"), .invalid("the server refused the request")),
            (Stub(status: 429), .tooManyRequests),
            (Stub(status: 500), .serverUnavailable),
            (Stub(status: 503), .serverUnavailable),
            (Stub(status: 302, headers: ["Location": "https://evil.example/"]), .notDexaFix),
            (Stub(status: 200, body: "<html>"), .decoding),
            (Stub(failure: -1009), .offline),
            (Stub(failure: -1001), .offline),
            (Stub(failure: -1202), .insecureConnection),
        ]
        for (stub, expected) in cases {
            let api = try client(MockTransport([stub]))
            await assertFails(expected) { try await api.me() }
        }
    }

    func testNoTokenInDescriptions() throws {
        let api = try client(MockTransport([]))
        var dumped = ""
        dump(api, to: &dumped)
        XCTAssertFalse("\(api) \(String(reflecting: api)) \(dumped)".contains(testToken))
    }

    func testTokenIsSentOnlyWhenNeeded() async throws {
        let mock = MockTransport([
            Stub(body: #"{"product":"dexafix","api":1,"features":["app-sign-in"],"x":1}"#),
            Stub(body: #"{"token":"dxf_a","expires_at":"2027-01-01T00:00:00Z","user":{"id":1}}"#),
            Stub(status: 204, body: ""),
        ])
        let api = try client(mock)
        let info = try await api.info()
        XCTAssertEqual(info.features, ["app-sign-in"])
        let token = try await api.exchange(code: "c", verifier: "v")
        XCTAssertEqual(token.token, "dxf_a")
        XCTAssertFalse("\(token)".contains("dxf_a"))
        try await api.signOut()

        let requests = mock.requests
        XCTAssertNil(requests[0].value(forHTTPHeaderField: "Authorization"))
        XCTAssertNil(requests[1].value(forHTTPHeaderField: "Authorization"))
        XCTAssertEqual(requests[2].value(forHTTPHeaderField: "Authorization"), "Bearer \(testToken)")
        XCTAssertEqual(requests[2].httpMethod, "DELETE")
        XCTAssertEqual(requests[2].url?.absoluteString, "https://dexa.example/api/v1/app/token")
    }

    func testWithoutATokenNothingIsSent() async throws {
        let mock = MockTransport([])
        let api = try client(mock, token: nil)
        await assertFails(.signedOut) { try await api.me() }
        XCTAssertTrue(mock.requests.isEmpty)
    }

    func testInfoOfAnotherServer() async throws {
        for stub in [Stub(status: 404), Stub(body: "<html>"), Stub(body: #"{"product":"other","api":1}"#),
                     Stub(status: 301)] {
            let api = try client(MockTransport([stub]))
            await assertFails(.notDexaFix) { try await api.info() }
        }
    }

    func testPaging() async throws {
        let mock = MockTransport([
            Stub(body: "[\(reading)]", headers: ["X-Next-Cursor": "a b"]),
            Stub(body: "[\(reading)]"),
        ])
        let all = try await client(mock).allReadings(userID: 2, query: ListQuery(limit: 1))
        XCTAssertEqual(all.count, 2)
        XCTAssertEqual(mock.requests[1].url?.absoluteString,
                       "https://dexa.example/api/v1/users/2/scale-readings?limit=1&before=a%20b")
    }

    func testPagingStopsOnARepeatedCursor() async throws {
        let stub = Stub(body: "[]", headers: ["X-Next-Cursor": "same"])
        let api = try client(MockTransport([stub, stub, stub]))
        await assertFails(.decoding) { try await api.allScans(userID: 2) }
    }

    func testEstimatesAndETag() async throws {
        let mock = MockTransport([
            Stub(body: #"{"days":[{"date":"2026-03-01T00:00:00Z","values":{"weight_kg":{"value":80,"origin":"held"}}}],"calibrations":[]}"#,
                 headers: ["ETag": "\"e1\""]),
            Stub(status: 304, body: ""),
        ])
        let api = try client(mock)
        guard case .modified(let estimates, let etag) = try await api.estimates(userID: 2) else {
            return XCTFail("not modified")
        }
        XCTAssertEqual(estimates.days.first?.date, Day(year: 2026, month: 3, day: 1))
        XCTAssertEqual(etag, "\"e1\"")
        let again = try await api.estimates(userID: 2, etag: etag)
        XCTAssertEqual(again, .notModified)
        XCTAssertEqual(mock.requests[1].value(forHTTPHeaderField: "If-None-Match"), "\"e1\"")
    }

    func testBatches() async throws {
        let mock = MockTransport([Stub(body: #"{"upserted":500}"#), Stub(body: #"{"upserted":500}"#),
                                  Stub(body: #"{"upserted":1}"#)])
        let readings = (0..<1001).map {
            NewReading(measuredAt: date("2026-03-01T07:00:00Z"), weightKg: 80, externalID: "\($0)")
        }
        let count = try await client(mock).addReadings(userID: 2, readings)
        XCTAssertEqual(count, 1001)
        XCTAssertEqual(mock.requests.count, 3)
        let body = String(decoding: mock.requests[2].httpBody ?? Data(), as: UTF8.self)
        XCTAssertEqual(body, #"[{"external_id":"1000","measured_at":"2026-03-01T07:00:00Z","method":"scale","source":"manual","weight_kg":80}]"#)
    }

    func testWrites() async throws {
        let mock = MockTransport([
            Stub(status: 201, body: #"{"id":5,"user_id":2,"measured_at":"2026-03-01T00:00:00Z"}"#),
            Stub(status: 204, body: ""),
            Stub(body: #"{"athlete_default":true,"method_ranking":["scale"],"weight_smoothing":true,"dexa_calibration":false}"#),
        ])
        let api = try client(mock)
        let scan = try await api.addScan(userID: 2, DexaScan(measuredAt: date("2026-03-01T00:00:00Z")))
        XCTAssertEqual(scan.id, 5)
        try await api.deleteReading(userID: 2, readingID: 9)
        let settings = try await api.updateSettings(userID: 2, UserSettings(athleteDefault: true, methodRanking: ["scale"]))
        XCTAssertEqual(settings.dexaCalibration, false)
        XCTAssertEqual(mock.requests[1].url?.path, "/api/v1/users/2/scale-readings/9")
        XCTAssertEqual(mock.requests[2].httpMethod, "PUT")
    }
}
