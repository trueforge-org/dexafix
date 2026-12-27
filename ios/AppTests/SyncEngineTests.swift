import DexaFixKit
import XCTest
@testable import DexaFix

final class SyncEngineTests: XCTestCase {
    private struct World {
        let credentials = FakeCredentials()
        let stateStore = FakeBlob()
        let switchStore = FakeBlob()
        let health = FakeHealth()
        let server = FakeServer()
        let engine: SyncEngine

        init() throws {
            engine = SyncEngine(credentials: credentials, stateStore: stateStore, switchStore: switchStore,
                                health: health, transport: server)
            try credentials.save(try signedIn())
        }

        var samples: Int { health.contents.with { $0.samples.count } }
    }

    func testWritesOnceAndAfterANewSwitch() async throws {
        let world = try World()
        try world.switchStore.saveSwitches([.weight])
        let first = await world.engine.sync()
        XCTAssertEqual(first, .synced(written: 1, deleted: 0, denied: []))
        let again = await world.engine.sync()
        XCTAssertEqual(again, .synced(written: 0, deleted: 0, denied: []))
        // The server answers 304; the new kind is still written.
        try world.switchStore.saveSwitches([.weight, .bodyFat])
        let more = await world.engine.sync()
        XCTAssertEqual(more, .synced(written: 1, deleted: 0, denied: []))
        XCTAssertEqual(world.samples, 2)
    }

    func testRunsOneAtATime() async throws {
        let world = try World()
        try world.switchStore.saveSwitches([.weight])
        async let one = world.engine.sync()
        async let two = world.engine.sync()
        _ = await (one, two)
        XCTAssertEqual(world.health.contents.with { $0.saves }, 1)
    }

    func testRecordsOnlyWhatWasSaved() async throws {
        let world = try World()
        try world.switchStore.saveSwitches([.weight])
        world.health.contents.with { $0.failure = .locked }
        let locked = await world.engine.sync()
        XCTAssertEqual(locked, .locked)
        let state = await world.engine.snapshot()
        XCTAssertTrue(state.export.written.isEmpty)
        world.health.contents.with { $0.failure = nil }
        let retried = await world.engine.sync()
        XCTAssertEqual(retried, .synced(written: 1, deleted: 0, denied: []))
    }

    func testDeniedKind() async throws {
        let world = try World()
        try world.switchStore.saveSwitches([.weight, .bodyFat])
        world.health.contents.with { $0.denied = [.bodyFat] }
        let result = await world.engine.sync()
        XCTAssertEqual(result, .synced(written: 1, deleted: 0, denied: [.bodyFat]))
    }

    func testAnEmptyAnswerDeletesOnlyWhenConfirmed() async throws {
        let world = try World()
        try world.switchStore.saveSwitches([.weight])
        _ = await world.engine.sync()
        world.server.settings.with {
            $0.days = "[]"
            $0.etag = "\"2\""
        }
        let asked = await world.engine.sync()
        XCTAssertEqual(asked, .needsConfirmation(count: 1))
        XCTAssertEqual(world.samples, 1)
        let confirmed = await world.engine.sync(confirmEmptyDeletion: true)
        XCTAssertEqual(confirmed, .synced(written: 0, deleted: 1, denied: []))
        XCTAssertEqual(world.samples, 0)
    }

    func testSignedOutByTheServer() async throws {
        let world = try World()
        world.server.settings.with { $0.unauthorised = true }
        let result = await world.engine.sync()
        XCTAssertEqual(result, .signedOut)
        XCTAssertNil(try world.credentials.load())
    }

    func testRemoval() async throws {
        let world = try World()
        try world.switchStore.saveSwitches([.weight])
        _ = await world.engine.sync()
        let result = await world.engine.removeAll()
        XCTAssertEqual(result.remaining, [])
        XCTAssertEqual(world.samples, 0)
        XCTAssertEqual(world.switchStore.loadSwitches(), [])
    }
}
