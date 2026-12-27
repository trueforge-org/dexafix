import DexaFixKit
import XCTest
@testable import DexaFix

@MainActor
final class AppModelTests: XCTestCase {
    private let credentials = FakeCredentials()
    private let health = FakeHealth()
    private let server = FakeServer()
    private lazy var authenticator = FakeAuthenticator()

    private func makeModel() -> AppModel {
        AppModel(dependencies: Dependencies(
            credentials: credentials, stateStore: FakeBlob(), switchStore: FakeBlob(), health: health,
            transport: server, authenticator: authenticator, deviceName: "Test phone"
        ))
    }

    func testSignInSwitchAndSignOut() async throws {
        let model = makeModel()
        await model.connect(to: "dexa.example")
        XCTAssertNil(model.connectError)
        XCTAssertEqual(model.account?.token, "dxf_test")
        XCTAssertEqual(model.latest.first?.text, "80.0 kg")

        await model.setType(.weight, on: true)
        XCTAssertEqual(health.contents.with { $0.samples.count }, 1)

        await model.signOut(removeSamples: true)
        XCTAssertNil(model.account)
        XCTAssertNil(try credentials.load())
        XCTAssertEqual(health.contents.with { $0.samples.count }, 0)
        XCTAssertTrue(server.settings.with { $0.requests.contains("DELETE /api/v1/app/token") })
        XCTAssertTrue(model.latest.isEmpty)
    }

    func testRefusedAndWrongAnswers() async {
        let model = makeModel()
        authenticator.refuse = true
        await model.connect(to: "dexa.example")
        XCTAssertEqual(model.connectError, "You did not allow this phone.")
        XCTAssertNil(model.account)

        authenticator.refuse = false
        authenticator.wrongState = true
        await model.connect(to: "dexa.example")
        XCTAssertNotNil(model.connectError)
        XCTAssertNil(model.account)
        XCTAssertFalse(server.settings.with { $0.requests.contains("POST /api/v1/app/token") })
    }

    func testBadAddress() async {
        let model = makeModel()
        await model.connect(to: "http://dexa.example")
        XCTAssertEqual(model.connectError, "The address must use https.")
        XCTAssertTrue(server.settings.with { $0.requests.isEmpty })
    }

    func testDeniedSwitchStaysOff() async throws {
        try credentials.save(try signedIn())
        health.contents.with { $0.denied = [.weight] }
        let model = makeModel()
        await model.setType(.weight, on: true)
        XCTAssertFalse(model.selected.contains(.weight))
        XCTAssertNotNil(model.notice)
    }
}
