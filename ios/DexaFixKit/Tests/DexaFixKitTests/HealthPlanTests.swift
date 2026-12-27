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
                      zone: TimeZone? = nil) throws -> HealthExportPlan {
        try outcome(days, state, selected: selected, now: now, zone: zone).plan
    }

    private func outcome(_ days: [EstimateDay], _ state: ExportState,
                         selected: Set<HealthType> = Set(HealthType.allCases), now: Date? = nil,
                         zone: TimeZone? = nil) throws -> HealthExportOutcome {
        HealthExportPlan.make(days: days, selected: selected, state: state, server: try testServer(), userID: 7,
                              timeZone: zone ?? self.zone, now: now ?? self.now)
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
    }

    func testAnEmptyAnswerNeedsConfirmation() throws {
        let state = try plan([day("2026-03-28"), day("2026-03-29")]).applied(to: ExportState())
        guard case .emptyAnswer(let deletion) = try outcome([], state) else {
            return XCTFail("an empty answer must not be carried out by itself")
        }
        XCTAssertEqual(deletion.deletes.count, 6)
        XCTAssertTrue(deletion.writes.isEmpty)
        // Nothing to lose: nothing to ask.
        XCTAssertEqual(try outcome([], ExportState()), .ready(HealthExportPlan(writes: [], deletes: [])))
        XCTAssertEqual(try outcome([], state, selected: []), .ready(HealthExportPlan(writes: [], deletes: [])))
        // A day that is left is an answer like any other.
        guard case .ready = try outcome([day("2026-03-28")], state) else { return XCTFail("not ready") }
    }

    func testNeverInTheFuture() throws {
        let early = date("2026-04-01T05:00:00Z")
        let today = try plan([day("2026-04-01"), day("2026-04-02")], selected: [.weight], now: early)
        XCTAssertEqual(today.writes.map { $0.date }, [early])
    }
}
