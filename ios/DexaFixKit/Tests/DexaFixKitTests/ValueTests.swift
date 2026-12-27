import Foundation
import XCTest
@testable import DexaFixKit

final class DayTests: XCTestCase {
    func testDates() {
        XCTAssertEqual(RFC3339.date(from: "1970-01-01T00:00:00Z")?.timeIntervalSince1970, 0)
        XCTAssertEqual(date("2026-03-01T08:00:00+01:00"), date("2026-03-01T07:00:00Z"))
        XCTAssertEqual(date("2026-03-01T07:00:00.5Z").timeIntervalSince(date("2026-03-01T07:00:00Z")), 0.5,
                       accuracy: 0.0001)
        XCTAssertNil(RFC3339.date(from: "2026-03-01"))
        XCTAssertNil(RFC3339.date(from: "2026-03-01T07:00:00"))
        XCTAssertEqual(RFC3339.string(from: date("2026-03-01T07:05:09Z")), "2026-03-01T07:05:09Z")
        XCTAssertEqual(RFC3339.string(from: date("1969-12-31T23:59:59.250Z")), "1969-12-31T23:59:59.250Z")
    }

    func testDays() {
        XCTAssertEqual(Day("2024-02-29T00:00:00Z")?.adding(days: 1), Day(year: 2024, month: 3, day: 1))
        XCTAssertNil(Day("2026/03/01"))
        let zone = TimeZone(identifier: "Europe/Amsterdam")!
        XCTAssertEqual(Day(date("2026-02-28T23:30:00Z"), in: zone), Day(year: 2026, month: 3, day: 1))
        XCTAssertEqual(Day(year: 2026, month: 3, day: 29).noon(in: zone), date("2026-03-29T10:00:00Z"))
        XCTAssertEqual(Day(year: 2026, month: 3, day: 28).noon(in: zone), date("2026-03-28T11:00:00Z"))
    }
}

final class UnitTests: XCTestCase {
    func testWeights() {
        XCTAssertEqual(WeightUnit(serverName: ""), .kilogram)
        XCTAssertEqual(WeightUnit.kilogram.body(83.954, decimals: 2), "83.95")
        XCTAssertEqual(WeightUnit.pound.body(83.95), "185.1")
        XCTAssertEqual(WeightUnit.stone.body(83.95), "13 st 3.1 lb")
        XCTAssertEqual(WeightUnit.stone.bodyUnit, "")
        XCTAssertEqual(WeightUnit.stone.massText(10), "22.0 lb")
        // 13.96 lb rounds up to a whole stone first.
        XCTAssertEqual(WeightUnit.stone.body(13.96 * WeightUnit.kgPerPound), "1 st 0.0 lb")
    }

    func testHeights() {
        XCTAssertEqual(HeightUnit.footInch.text(180), "5 ft 10.9 in")
        XCTAssertEqual(HeightUnit.footInch.text(182.88), "6 ft 0 in")
        XCTAssertEqual(HeightUnit.centimetre.text(180), "180 cm")
    }
}
