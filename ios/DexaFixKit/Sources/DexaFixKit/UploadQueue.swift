import Foundation

/// The readings that still have to be sent, without duplicates.
public struct UploadQueueState: Sendable, Equatable, Codable {
    public private(set) var items: [NewReading]

    public init(items: [NewReading] = []) {
        self.items = items
    }

    private static func key(_ reading: NewReading) -> String? {
        reading.externalID.map { "\(reading.source)/\($0)" }
    }

    /// A reading with the same source and external id replaces the queued one.
    public mutating func add(_ readings: [NewReading]) {
        for reading in readings {
            if let key = UploadQueueState.key(reading),
               let index = items.firstIndex(where: { UploadQueueState.key($0) == key }) {
                items[index] = reading
            } else {
                items.append(reading)
            }
        }
    }

    /// Takes out exactly these; one that was replaced in the meantime stays.
    public mutating func remove(_ readings: [NewReading]) {
        for reading in readings {
            if let index = items.firstIndex(of: reading) { items.remove(at: index) }
        }
    }

    public mutating func remove(externalIDs: Set<String>) {
        items.removeAll { item in
            guard let id = item.externalID else { return false }
            return externalIDs.contains(id)
        }
    }
}

/// Where the queue is kept.
public protocol QueueStorage: Sendable {
    /// Nil when nothing was stored yet.
    func load() throws -> Data?
    func save(_ data: Data) throws
}

public struct FileQueueStorage: QueueStorage {
    public let url: URL

    public init(url: URL) {
        self.url = url
    }

    public func load() throws -> Data? {
        if !FileManager.default.fileExists(atPath: url.path) { return nil }
        return try Data(contentsOf: url)
    }

    public func save(_ data: Data) throws {
        try data.write(to: url, options: .atomic)
    }
}

public struct FlushReport: Sendable, Equatable {
    public struct Rejected: Sendable, Equatable {
        public let reading: NewReading
        public let message: String
    }

    public var uploaded = 0
    /// Refused as invalid and dropped.
    public var rejected: [Rejected] = []
    public var remaining = 0
    /// Why the flush stopped early; the remaining items stay queued.
    public var failure: APIError?
}

public actor UploadQueue {
    private let storage: any QueueStorage
    private var state: UploadQueueState
    private var flushing = false

    /// A stored queue that cannot be read is an error, so that it is not silently overwritten.
    public init(storage: any QueueStorage) throws {
        self.storage = storage
        if let data = try storage.load() {
            state = try DexaJSON.decoder().decode(UploadQueueState.self, from: data)
        } else {
            state = UploadQueueState()
        }
    }

    public var pending: [NewReading] { state.items }

    public func enqueue(_ readings: [NewReading]) throws {
        state.add(readings)
        try persist()
    }

    public func remove(externalIDs: Set<String>) throws {
        state.remove(externalIDs: externalIDs)
        try persist()
    }

    public func clear() throws {
        state = UploadQueueState()
        try persist()
    }

    /// Sends what is queued. A batch the server calls invalid is halved until the bad reading is
    /// found; any other failure stops and keeps the rest. A second call while one runs does nothing.
    public func flush(_ upload: @Sendable ([NewReading]) async throws -> Void) async throws -> FlushReport {
        var report = FlushReport()
        if flushing {
            report.remaining = state.items.count
            return report
        }
        flushing = true
        defer { flushing = false }

        let snapshot = state.items
        var batches: [[NewReading]] = []
        var start = 0
        while start < snapshot.count {
            let end = min(start + APIClient.maxBatch, snapshot.count)
            batches.append(Array(snapshot[start..<end]))
            start = end
        }
        while !batches.isEmpty {
            let batch = batches.removeFirst()
            do {
                try await upload(batch)
                state.remove(batch)
                report.uploaded += batch.count
                try persist()
            } catch APIError.invalid(let message) {
                if batch.count == 1 {
                    state.remove(batch)
                    report.rejected.append(FlushReport.Rejected(reading: batch[0], message: message))
                    try persist()
                } else {
                    let half = batch.count / 2
                    batches.insert(Array(batch[half...]), at: 0)
                    batches.insert(Array(batch[..<half]), at: 0)
                }
            } catch let error as APIError {
                report.failure = error
                break
            }
        }
        report.remaining = state.items.count
        return report
    }

    private func persist() throws {
        try storage.save(try DexaJSON.encoder().encode(state))
    }
}
