import DexaFixKit
import Foundation
import Observation
import UIKit

/// What the model works with; tests give their own.
struct Dependencies {
    var credentials: any CredentialStore
    var stateStore: any BlobStore
    var switchStore: any BlobStore
    var health: any HealthWriting
    var transport: any Transport
    var authenticator: any WebAuthenticating
    var deviceName: String

    @MainActor
    static func live() -> Dependencies {
        Dependencies(
            credentials: KeychainCredentialStore(service: Bundle.main.bundleIdentifier ?? "org.trueforge.dexafix"),
            stateStore: FileBlobStore(name: "sync.json"),
            switchStore: FileBlobStore(name: "switches.json"),
            health: HealthKitWriter(),
            transport: URLSessionTransport(),
            authenticator: BrowserSignIn(),
            deviceName: UIDevice.current.name
        )
    }
}

/// The newest estimate of one kind.
struct LatestValue: Equatable {
    let type: HealthType
    let text: String
    let day: Day
}

@MainActor
@Observable
final class AppModel {
    static let feature = "app-sign-in"

    /// Nil when signed out.
    private(set) var account: Credentials?
    private(set) var selected: Set<HealthType> = []
    private(set) var state = SyncState()
    private(set) var syncing = 0
    private(set) var connecting = false
    private(set) var connectError: String?
    var notice: String?
    /// How many samples an empty answer of the server would delete; ask before doing it.
    var deletionToConfirm: Int?

    private var signingOut = false
    private let dependencies: Dependencies
    private let engine: SyncEngine

    init(dependencies: Dependencies) {
        self.dependencies = dependencies
        engine = SyncEngine(
            credentials: dependencies.credentials, stateStore: dependencies.stateStore,
            switchStore: dependencies.switchStore, health: dependencies.health, transport: dependencies.transport
        )
        account = try? dependencies.credentials.load()
        selected = dependencies.switchStore.loadSwitches()
    }

    var latest: [LatestValue] {
        guard let account, let days = state.estimates?.days else { return [] }
        let unit = account.user.weight
        return HealthType.allCases.compactMap { type -> LatestValue? in
            // Days are newest first.
            for day in days {
                if let estimate = day.values[type.field] {
                    let text: String
                    switch type {
                    case .weight: text = unit.bodyText(estimate.value)
                    case .bodyFat: text = String(format: "%.1f %%", estimate.value)
                    case .leanBodyMass: text = unit.massText(estimate.value)
                    }
                    return LatestValue(type: type, text: text, day: day.date)
                }
            }
            return nil
        }
    }

    var statusText: String? {
        state.lastResult.map { Messages.text(for: $0) }
    }

    func start() async {
        await refresh()
        await syncNow()
    }

    private func refresh() async {
        do {
            account = try dependencies.credentials.load()
        } catch {
            // Locked: keep what is shown.
        }
        selected = dependencies.switchStore.loadSwitches()
        state = await engine.snapshot()
    }

    // MARK: sign-in

    func connect(to address: String) async {
        if connecting { return }
        connecting = true
        connectError = nil
        defer { connecting = false }
        do {
            try await signIn(address)
        } catch let error as ServerAddress.ParseError {
            connectError = Messages.text(for: error)
            return
        } catch let error as APIError {
            connectError = Messages.text(for: error)
            return
        } catch SignInError.cancelled {
            return
        } catch is AppCallback.ParseError {
            connectError = "The answer of the sign-in page did not match. Try again."
            return
        } catch {
            connectError = "Signing in did not work. Try again."
            return
        }
        await refresh()
        if account != nil { await syncNow() }
    }

    private func signIn(_ address: String) async throws {
        let server = try ServerAddress(address)
        let client = APIClient(server: server, transport: dependencies.transport)
        let info = try await client.info()
        guard info.features.contains(AppModel.feature) else { throw APIError.notDexaFix }

        let pkce = PKCE()
        let state = AppLinks.newState()
        guard let url = AppLinks.authorizeURL(server: server, challenge: pkce.challenge, state: state,
                                              device: dependencies.deviceName)
        else { throw SignInError.failed }
        let answer = try await dependencies.authenticator.authenticate(url: url, callbackScheme: "dexafix")
        switch try AppCallback.parse(answer, expectedState: state) {
        case .signInRefused:
            connectError = "You did not allow this phone."
        case .signedIn(let code):
            let token = try await client.exchange(code: code, verifier: pkce.verifier)
            try dependencies.credentials.save(Credentials(
                server: server.origin, token: token.token, expiresAt: token.expiresAt, user: token.user
            ))
        }
    }

    /// Forgets the token and tells the server; with `removeSamples` our Health samples go first.
    func signOut(removeSamples: Bool) async {
        signingOut = true
        defer { signingOut = false }
        let used = account
        do {
            try dependencies.credentials.delete()
        } catch {
            notice = "Signing out did not work. Unlock the phone and try again."
            return
        }
        account = nil
        var problems: [String] = []
        if let used, let server = try? ServerAddress(used.server) {
            do {
                try await APIClient(server: server, token: used.token, transport: dependencies.transport).signOut()
            } catch APIError.signedOut {
                // The token was already gone.
            } catch {
                problems.append("The server was not told. Remove this phone's token on the website, " +
                    "under Settings, Security.")
            }
        }
        if removeSamples, let problem = await removal() { problems.append(problem) }
        await engine.forgetAccount()
        await refresh()
        if !problems.isEmpty { notice = problems.joined(separator: "\n") }
    }

    // MARK: Health

    func setType(_ type: HealthType, on: Bool) async {
        if on {
            guard dependencies.health.isAvailable else {
                notice = Messages.text(for: SyncResult.healthUnavailable)
                return
            }
            do {
                try await dependencies.health.requestWriteAccess([type])
            } catch {
                notice = "Health could not be asked for permission."
                return
            }
            guard dependencies.health.canWrite(type) else {
                notice = "Health does not allow writing \(Messages.names([type])). Change this in the Health app, " +
                    "under Sharing, Apps, DexaFix."
                return
            }
        }
        var next = dependencies.switchStore.loadSwitches()
        if on { next.insert(type) } else { next.remove(type) }
        do {
            try dependencies.switchStore.saveSwitches(next)
        } catch {
            notice = "The switch could not be saved."
            return
        }
        selected = next
        if on { await syncNow() }
    }

    func syncNow(confirmEmptyDeletion: Bool = false) async {
        if account == nil { return }
        syncing += 1
        defer { syncing -= 1 }
        let result = await engine.sync(confirmEmptyDeletion: confirmEmptyDeletion)
        await refresh()
        switch result {
        case .needsConfirmation(let count):
            deletionToConfirm = count
        case .signedOut:
            // The server ended the sign-in, unless the person is signing out right now.
            if !signingOut {
                account = nil
                connectError = Messages.text(for: APIError.signedOut)
                await engine.forgetAccount()
                await refresh()
            }
        default:
            break
        }
    }

    func removeSamples() async {
        notice = await removal() ?? "The samples DexaFix wrote were removed from Health. The switches are now off."
        await refresh()
    }

    /// Nil when all is gone.
    private func removal() async -> String? {
        let result = await engine.removeAll()
        if result.remaining.isEmpty { return nil }
        return "Not everything could be removed (\(Messages.names(result.remaining))). Unlock the phone and allow " +
            "DexaFix in the Health app, or delete the data there."
    }
}
