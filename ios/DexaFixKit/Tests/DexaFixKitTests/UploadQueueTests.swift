import Foundation
import XCTest
@testable import DexaFixKit

private final class MemoryStorage: QueueStorage, @unchecked Sendable {
    private let lock = NSLock()
    private var data: Data?

    func load() throws -> Data? {
        lock.lock()
        defer { lock.unlock() }
        return data
    }

    func save(_ new: Data) throws {
        lock.lock()
        defer { lock.unlock() }
        data = new
    }
}

private func reading(_ id: String, _ weight: Double = 80) -> NewReading {
    NewReading(measuredAt: date("2026-03-01T07:00:00Z"), weightKg: weight, source: "applehealth", externalID: id)
}

final class UploadQueueTests: XCTestCase {
    func testDeduplicatesAndPersists() async throws {
        let storage = MemoryStorage()
        let queue = try UploadQueue(storage: storage)
        try await queue.enqueue([reading("a"), reading("b")])
        try await queue.enqueue([reading("a", 81)])
        let reopened = try UploadQueue(storage: storage)
        let pending = await reopened.pending
        XCTAssertEqual(pending, [reading("a", 81), reading("b")])
    }

    func testKeepsItemsOnFailure() async throws {
        let queue = try UploadQueue(storage: MemoryStorage())
        try await queue.enqueue([reading("a")])
        let report = try await queue.flush { _ in throw APIError.offline }
        XCTAssertEqual(report.failure, .offline)
        XCTAssertEqual(report.remaining, 1)
        let after = try await queue.flush { _ in }
        XCTAssertEqual(after.uploaded, 1)
        XCTAssertEqual(after.remaining, 0)
    }

    func testFindsTheBadItem() async throws {
        let queue = try UploadQueue(storage: MemoryStorage())
        try await queue.enqueue((0..<9).map { reading("\($0)") })
        let report = try await queue.flush { batch in
            if batch.contains(where: { $0.externalID == "6" }) { throw APIError.invalid("bad") }
        }
        XCTAssertEqual(report.uploaded, 8)
        XCTAssertEqual(report.rejected, [FlushReport.Rejected(reading: reading("6"), message: "bad")])
        XCTAssertEqual(report.remaining, 0)
        XCTAssertNil(report.failure)
    }

    func testRemove() async throws {
        let queue = try UploadQueue(storage: MemoryStorage())
        try await queue.enqueue([reading("a"), reading("b")])
        try await queue.remove(externalIDs: ["a"])
        let pending = await queue.pending
        XCTAssertEqual(pending, [reading("b")])
    }
}
