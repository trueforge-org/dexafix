import DexaFixKit
import Foundation

enum SyncResult: Equatable, Sendable, Codable {
    /// `denied` are switched-on kinds Health does not let us write.
    case synced(written: Int, deleted: Int, denied: [HealthType])
    /// The server has no estimates at all; `count` samples would be deleted.
    case needsConfirmation(count: Int)
    case signedOut
    case locked
    case healthUnavailable
    case failed(String)
}

struct RemovalResult: Equatable, Sendable {
    /// Kinds whose samples are still in Health.
    var remaining: [HealthType]
}

/// Brings Apple Health up to date with the server's estimates. Its work runs one at a time.
actor SyncEngine {
    static let batch = 200

    private let credentials: any CredentialStore
    private let stateStore: any BlobStore
    private let switchStore: any BlobStore
    private let health: any HealthWriting
    private let transport: any Transport
    private let now: @Sendable () -> Date
    private var tail: Task<Void, Never>?

    init(credentials: any CredentialStore, stateStore: any BlobStore, switchStore: any BlobStore,
         health: any HealthWriting, transport: any Transport, now: @escaping @Sendable () -> Date = { Date() }) {
        self.credentials = credentials
        self.stateStore = stateStore
        self.switchStore = switchStore
        self.health = health
        self.transport = transport
        self.now = now
    }

    /// `confirmEmptyDeletion` carries out the deletion an empty answer asks for.
    func sync(confirmEmptyDeletion: Bool = false) async -> SyncResult {
        await inTurn { await self.syncAndRecord(confirmEmptyDeletion) }
    }

    /// Removes every sample we wrote and switches all kinds off, so that they do not come back.
    func removeAll() async -> RemovalResult {
        await inTurn { await self.performRemoval() }
    }

    /// Forgets the cached estimates of the account. What was written to Health stays known.
    func forgetAccount() async {
        await inTurn { await self.performForget() }
    }

    func snapshot() -> SyncState {
        (try? stateStore.loadState()) ?? SyncState()
    }

    private func inTurn<T: Sendable>(_ work: @escaping @Sendable () async -> T) async -> T {
        let previous = tail
        let task = Task<T, Never> {
            _ = await previous?.value
            return await work()
        }
        tail = Task { _ = await task.value }
        return await withTaskCancellationHandler {
            await task.value
        } onCancel: {
            task.cancel()
        }
    }

    private func isCurrent(_ used: Credentials) -> Bool {
        (try? credentials.load())?.token == used.token
    }

    private func syncAndRecord(_ confirmEmptyDeletion: Bool) async -> SyncResult {
        let result = await perform(confirmEmptyDeletion)
        if result == .signedOut { return result }
        if var state = try? stateStore.loadState() {
            state.lastResult = result
            if case .synced = result { state.lastSync = now() }
            try? stateStore.saveState(state)
        }
        return result
    }

    private func perform(_ confirmEmptyDeletion: Bool) async -> SyncResult {
        var used: Credentials
        do {
            guard let stored = try credentials.load() else { return .signedOut }
            used = stored
        } catch {
            return .locked
        }
        do {
            var state = try stateStore.loadState()
            let server = try ServerAddress(used.server)
            let client = APIClient(server: server, token: used.token, transport: transport)

            let me = try await client.me()
            guard isCurrent(used) else { return .signedOut }
            if me != used.user {
                used.user = me
                try credentials.save(used)
            }

            let account = HealthExportPlan.identifierPrefix(server: server, userID: me.id)
            if state.account != account {
                state.account = account
                state.etag = nil
                state.estimates = nil
            }
            // The last answer is kept, so that "not modified" still exports newly switched-on kinds.
            switch try await client.estimates(userID: me.id, etag: state.estimates == nil ? nil : state.etag) {
            case .notModified:
                break
            case .modified(let estimates, let etag):
                state.estimates = estimates
                state.etag = etag
            }
            guard isCurrent(used) else { return .signedOut }
            try stateStore.saveState(state)

            let selected = switchStore.loadSwitches()
            guard !selected.isEmpty, let estimates = state.estimates else {
                return .synced(written: 0, deleted: 0, denied: [])
            }
            guard health.isAvailable else { return .healthUnavailable }
            let outcome = HealthExportPlan.make(
                days: estimates.days, selected: selected, state: state.export, server: server,
                userID: me.id, timeZone: me.timeZone, now: now()
            )
            if case .emptyAnswer(let deletion) = outcome, !confirmEmptyDeletion {
                return .needsConfirmation(count: deletion.deletes.count)
            }
            return try await apply(outcome.plan, selected: selected, state: &state, used: used)
        } catch APIError.signedOut {
            if isCurrent(used) { try? credentials.delete() }
            return .signedOut
        } catch let error as APIError {
            return .failed(Messages.text(for: error))
        } catch HealthWriteError.locked {
            return .locked
        } catch HealthWriteError.unavailable {
            return .healthUnavailable
        } catch HealthWriteError.failed(let message) {
            return .failed(message)
        } catch is CancellationError {
            return .failed("The sync was stopped. It will be tried again.")
        } catch {
            return .failed("The sync did not work. It will be tried again.")
        }
    }

    /// Records each batch only after Health took it.
    private func apply(_ plan: HealthExportPlan, selected: Set<HealthType>, state: inout SyncState,
                       used: Credentials) async throws -> SyncResult {
        var written = 0
        var deleted = 0
        var denied: [HealthType] = []
        for type in HealthType.allCases where selected.contains(type) {
            guard health.canWrite(type) else {
                denied.append(type)
                continue
            }
            let writes = plan.writes.filter { $0.type == type }
            let deletes = plan.deletes.filter { state.export.written[$0]?.type == type }
            do {
                for start in stride(from: 0, to: writes.count, by: SyncEngine.batch) {
                    try Task.checkCancellation()
                    guard isCurrent(used) else { return .signedOut }
                    let part = Array(writes[start..<min(start + SyncEngine.batch, writes.count)])
                    try await health.save(part)
                    for sample in part { state.export.record(sample) }
                    try stateStore.saveState(state)
                    written += part.count
                }
                for start in stride(from: 0, to: deletes.count, by: SyncEngine.batch) {
                    try Task.checkCancellation()
                    guard isCurrent(used) else { return .signedOut }
                    let part = Array(deletes[start..<min(start + SyncEngine.batch, deletes.count)])
                    try await health.delete(identifiers: part, type: type)
                    for identifier in part { state.export.forget(identifier) }
                    try stateStore.saveState(state)
                    deleted += part.count
                }
            } catch HealthWriteError.denied {
                denied.append(type)
            }
        }
        return .synced(written: written, deleted: deleted, denied: denied)
    }

    private func performRemoval() async -> RemovalResult {
        var remaining: [HealthType] = []
        do {
            try switchStore.saveSwitches([])
            var state = try stateStore.loadState()
            for type in HealthType.allCases {
                let known = state.export.written.filter { $0.value.type == type }.map { $0.key }
                guard health.canWrite(type) else {
                    if !known.isEmpty { remaining.append(type) }
                    continue
                }
                do {
                    try await health.deleteAll(type: type)
                    for identifier in known { state.export.forget(identifier) }
                    try stateStore.saveState(state)
                } catch {
                    remaining.append(type)
                }
            }
        } catch {
            remaining = HealthType.allCases
        }
        return RemovalResult(remaining: remaining)
    }

    private func performForget() {
        guard var state = try? stateStore.loadState() else { return }
        state.account = ""
        state.etag = nil
        state.estimates = nil
        state.lastSync = nil
        state.lastResult = nil
        try? stateStore.saveState(state)
    }
}
