import Foundation
import XCTest
@testable import DexaFixKit

final class HealthExportTests: XCTestCase {
    private let zone = TimeZone(identifier: "Europe/Amsterdam")!
    private let now = date("2026-04-01T20:00:00Z")

    private func day(_ text: String, weight: Double = 80, fat: Double = 20) -> EstimateDay {
        EstimateDay(date: Day(text)!, values: [
            "weight_kg": EstimateValue(value: weight),
            "fat_ratio_pct": EstimateValue(value: fat),
            "fat_free_mass_kg": EstimateValue(value: 64),
            "lean_mass_kg": EstimateValue(value: 61),
        ])
    }

    private func plan(_ days: [EstimateDay], _ state: ExportState = ExportState(),
                      selected: Set<HealthType> = Set(HealthType.allCases), now: Date? = nil,
                      zone: TimeZone? = nil, remove: Bool = false) throws -> HealthExportPlan {
        HealthExportPlan.make(days: days, selected: selected, state: state, server: try testServer(), userID: 7,
                              timeZone: zone ?? self.zone, now: now ?? self.now, removeUnselected: remove)
    }

    func testFirstRunAndRepeat() throws {
        let first = try plan([day("2026-03-29"), day("2026-03-28")])
        XCTAssertEqual(first.writes.count, 6)
        XCTAssertEqual(first.writes[0].identifier, "dexafix/dexa.example/7/weight/2026-03-28")
        XCTAssertEqual(first.writes[1].value, 0.2, accuracy: 1e-9)
        XCTAssertEqual(first.writes[2].value, 64)
        // Local noon on both sides of the change to summer time.
        XCTAssertEqual(first.writes[0].date, date("2026-03-28T11:00:00Z"))
        XCTAssertEqual(first.writes[3].date, date("2026-03-29T10:00:00Z"))

        let state = first.applied(to: ExportState())
        let again = try plan([day("2026-03-29"), day("2026-03-28")], state)
        XCTAssertTrue(again.writes.isEmpty)
        XCTAssertTrue(again.deletes.isEmpty)
        // Floating noise and a change of time zone rewrite nothing.
        let noisy = try plan([day("2026-03-29", weight: 80.000001, fat: 20.04), day("2026-03-28")], state,
                             zone: TimeZone(identifier: "Asia/Tokyo")!)
        XCTAssertTrue(noisy.writes.isEmpty)
    }

    func testChangedValueRisesTheVersion() throws {
        let state = try plan([day("2026-03-28")]).applied(to: ExportState())
        let changed = try plan([day("2026-03-28", weight: 80.5)], state)
        XCTAssertEqual(changed.writes.count, 1)
        XCTAssertEqual(changed.writes[0].value, 80.5)
        XCTAssertGreaterThan(changed.writes[0].version,
                             state.written[changed.writes[0].identifier]!.version)
    }

    func testRemovedDaysAndTypes() throws {
        let state = try plan([day("2026-03-28"), day("2026-03-29")]).applied(to: ExportState())
        let gone = try plan([day("2026-03-28")], state)
        XCTAssertEqual(gone.deletes.count, 3)
        XCTAssertTrue(gone.deletes.allSatisfy { $0.hasSuffix("2026-03-29") })
        XCTAssertEqual(gone.applied(to: state).written.count, 3)

        let kept = try plan([day("2026-03-28"), day("2026-03-29")], state, selected: [.weight])
        XCTAssertTrue(kept.deletes.isEmpty)
        let removed = try plan([day("2026-03-28"), day("2026-03-29")], state, selected: [.weight], remove: true)
        XCTAssertEqual(removed.deletes.count, 4)
    }

    func testNeverInTheFuture() throws {
        let early = date("2026-04-01T05:00:00Z")
        let today = try plan([day("2026-04-01"), day("2026-04-02")], selected: [.weight], now: early)
        XCTAssertEqual(today.writes.map { $0.date }, [early])
    }
}

final class HealthImportTests: XCTestCase {
    private let zone = TimeZone(identifier: "Europe/Amsterdam")!

    private func sample(_ uuid: String, _ type: HealthType, _ value: Double, _ time: String,
                        source: String = "com.example.scale", ours: Bool = false) -> ImportSample {
        ImportSample(uuid: uuid, type: type, value: value, date: date(time), sourceBundleID: source, isOurs: ours)
    }

    private func plan(_ samples: [ImportSample], existing: [ScaleReading] = [],
                      deleted: [String] = []) -> HealthImportPlan {
        HealthImportPlan.make(samples: samples, chosenSources: ["com.example.scale"], existing: existing,
                              deletedUUIDs: deleted, timeZone: zone, now: date("2026-04-01T00:00:00Z"))
    }

    func testJoins() {
        let result = plan([
            sample("W", .weight, 80, "2026-03-01T07:00:00Z"),
            sample("F", .bodyFat, 0.213, "2026-03-01T07:00:30Z"),
            sample("L", .leanBodyMass, 63, "2026-03-01T06:59:10Z"),
            sample("LATE", .bodyFat, 0.3, "2026-03-01T07:05:00Z"),
        ])
        XCTAssertEqual(result.uploads.count, 1)
        XCTAssertEqual(result.uploads[0].externalID, "W")
        XCTAssertEqual(result.uploads[0].source, "applehealth")
        XCTAssertEqual(result.uploads[0].method, "scale")
        XCTAssertEqual(result.uploads[0].fatRatioPct, 21.3)
        XCTAssertEqual(result.uploads[0].fatFreeMassKg, 63)
        XCTAssertEqual(result.skipped, [HealthImportPlan.Skipped(uuid: "LATE", reason: .noWeight)])
    }

    func testSkips() {
        let other = ScaleReading(id: 1, userID: 7, measuredAt: date("2026-02-28T23:30:00Z"), weightKg: 80,
                                 source: "withings")
        let result = plan([
            sample("OURS", .weight, 80, "2026-03-02T07:00:00Z", ours: true),
            sample("SRC", .weight, 80, "2026-03-02T07:00:00Z", source: "com.example.other"),
            sample("DAY", .weight, 80, "2026-03-01T07:00:00Z"),
            sample("BAD", .weight, 0, "2026-03-03T07:00:00Z"),
        ], existing: [other])
        XCTAssertTrue(result.uploads.isEmpty)
        let reasons = Dictionary(uniqueKeysWithValues: result.skipped.map { ($0.uuid, $0.reason) })
        XCTAssertEqual(reasons["OURS"], .ours)
        XCTAssertEqual(reasons["SRC"], .sourceNotChosen)
        XCTAssertEqual(reasons["DAY"], .dayHasOtherSource)
        XCTAssertEqual(reasons["BAD"], .implausible)
    }

    func testRepeatAndDeletions() {
        let mine = ScaleReading(id: 5, userID: 7, measuredAt: date("2026-03-01T07:00:00Z"), weightKg: 80,
                                source: "applehealth", externalID: "W")
        let manual = ScaleReading(id: 6, userID: 7, measuredAt: date("2026-02-01T07:00:00Z"), weightKg: 80,
                                  source: "manual", externalID: "M")
        let weight = sample("W", .weight, 80, "2026-03-01T07:00:00Z")
        XCTAssertTrue(plan([weight], existing: [mine]).uploads.isEmpty)
        // A body fat that arrives later completes the reading.
        let fat = sample("F", .bodyFat, 0.2, "2026-03-01T07:00:00Z")
        XCTAssertEqual(plan([weight, fat], existing: [mine]).uploads.count, 1)

        let result = plan([weight], existing: [mine, manual], deleted: ["w", "M", "unknown"])
        XCTAssertEqual(result.deletions, [5])
        XCTAssertTrue(result.uploads.isEmpty)
    }
}
