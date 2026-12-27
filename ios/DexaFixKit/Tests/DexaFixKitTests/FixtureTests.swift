import Foundation
import XCTest
@testable import DexaFixKit

/// The example answers in ios/fixtures, which a Go test keeps true.
final class FixtureTests: XCTestCase {
    private func load<T: Decodable>(_ type: T.Type, _ name: String) throws -> T {
        var url = URL(fileURLWithPath: #filePath)
        // FixtureTests.swift, DexaFixKitTests, Tests, DexaFixKit
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("fixtures")
        url.appendPathComponent(name)
        return try DexaJSON.decoder().decode(type, from: Data(contentsOf: url))
    }

    func testSignInFixtures() throws {
        let info = try load(ServerInfo.self, "info.json")
        XCTAssertEqual(info.product, "dexafix")
        XCTAssertEqual(info.api, 1)
        XCTAssertGreaterThan(try load(Me.self, "me.json").id, 0)
        let token = try load(TokenResponse.self, "token.json")
        XCTAssertTrue(token.token.hasPrefix("dxf_"))
        XCTAssertNotNil(token.expiresAt)
    }

    func testDataFixtures() throws {
        XCTAssertFalse(try load(Estimates.self, "estimates.json").days.isEmpty)
        XCTAssertFalse(try load([ScaleReading].self, "scale-readings.json").isEmpty)
        XCTAssertFalse(try load([DexaScan].self, "dexa-scans.json").isEmpty)
        XCTAssertFalse(try load([ServerMeasurement].self, "measurements.json").isEmpty)
        XCTAssertFalse(try load(UserSettings.self, "settings.json").methodRanking.isEmpty)
        XCTAssertFalse(try load([String: String].self, "error.json")["error", default: ""].isEmpty)
    }
}
