import Foundation

/// The kinds of Apple Health samples the app syncs.
public enum HealthType: String, Sendable, Codable, CaseIterable {
    case weight
    case bodyFat
    case leanBodyMass

    /// The estimate field that is written. Apple's lean body mass is everything but fat, so it is
    /// the fat-free mass, not DexaFix's lean mass.
    public var field: String {
        switch self {
        case .weight: return "weight_kg"
        case .bodyFat: return "fat_ratio_pct"
        case .leanBodyMass: return "fat_free_mass_kg"
        }
    }

    /// The step values are rounded to, in the server's unit (kg or percent).
    var step: Double {
        switch self {
        case .weight: return 0.01
        case .bodyFat: return 0.1
        case .leanBodyMass: return 0.05
        }
    }

    func rounded(_ value: Double) -> Double {
        let perUnit = (1 / step).rounded()
        return (value * perUnit).rounded() / perUnit
    }
}

/// What was last written for one sample.
public struct WrittenValue: Sendable, Equatable, Codable {
    public let type: HealthType
    public let day: Day
    /// In the server's unit.
    public let value: Double
    public let version: Int

    public init(type: HealthType, day: Day, value: Double, version: Int) {
        self.type = type
        self.day = day
        self.value = value
        self.version = version
    }
}

/// A sample to save in HealthKit, with its sync identifier and version.
public struct ExportSample: Sendable, Equatable {
    public let identifier: String
    public let version: Int
    public let type: HealthType
    public let day: Day
    /// What HealthKit takes: kg, or a fraction from 0 to 1 for body fat.
    public let value: Double
    public let date: Date
    public let written: WrittenValue
}

/// What Health holds of ours, by sync identifier. Keep it between runs.
public struct ExportState: Sendable, Equatable, Codable {
    public var written: [String: WrittenValue]

    public init(written: [String: WrittenValue] = [:]) {
        self.written = written
    }

    public mutating func record(_ sample: ExportSample) {
        written[sample.identifier] = sample.written
    }

    public mutating func forget(_ identifier: String) {
        written[identifier] = nil
    }
}

/// What `HealthExportPlan.make` found.
public enum HealthExportOutcome: Sendable, Equatable {
    /// Carry it out.
    case ready(HealthExportPlan)
    /// The server answered with no days at all although samples were written before. The plan would
    /// delete them: ask the person, and carry it out only when they agree.
    case emptyAnswer(deletion: HealthExportPlan)

    public var plan: HealthExportPlan {
        switch self {
        case .ready(let plan): return plan
        case .emptyAnswer(let plan): return plan
        }
    }
}

public struct HealthExportPlan: Sendable, Equatable {
    /// Oldest first.
    public let writes: [ExportSample]
    /// Sync identifiers of samples to delete.
    public let deletes: [String]

    public static func identifierPrefix(server: ServerAddress, userID: Int64) -> String {
        "dexafix/\(server.host)/\(userID)/"
    }

    /// `days` must be the whole answer of the estimates call: a day that is not in it is deleted.
    /// Types that are not selected are left alone.
    public static func make(
        days: [EstimateDay], selected: Set<HealthType>, state: ExportState, server: ServerAddress,
        userID: Int64, timeZone: TimeZone, now: Date
    ) -> HealthExportOutcome {
        let prefix = identifierPrefix(server: server, userID: userID)
        var writes: [ExportSample] = []
        var present = Set<String>()
        for day in days.sorted(by: { $0.date < $1.date }) {
            // A day that has not begun cannot have a sample yet.
            if day.date > Day(now, in: timeZone) { continue }
            for type in HealthType.allCases where selected.contains(type) {
                guard let estimate = day.values[type.field], estimate.value.isFinite, estimate.value > 0 else { continue }
                if type == .bodyFat && estimate.value > 100 { continue }
                let identifier = "\(prefix)\(type.rawValue)/\(day.date)"
                present.insert(identifier)
                let old = state.written[identifier]
                // Three quarters of a step: a value near a rounding edge is not rewritten for noise.
                if let old, abs(estimate.value - old.value) < type.step * 0.75 { continue }
                let value = type.rounded(estimate.value)
                // Seconds since 1970 keep the version rising when the state was lost.
                let version = max((old?.version ?? 0) + 1, Int(now.timeIntervalSince1970))
                writes.append(ExportSample(
                    identifier: identifier, version: version, type: type, day: day.date,
                    value: type == .bodyFat ? value / 100 : value,
                    date: min(day.date.noon(in: timeZone), now),
                    written: WrittenValue(type: type, day: day.date, value: value, version: version)
                ))
            }
        }
        var deletes: [String] = []
        for (identifier, old) in state.written where identifier.hasPrefix(prefix) && selected.contains(old.type) {
            if !present.contains(identifier) { deletes.append(identifier) }
        }
        let plan = HealthExportPlan(writes: writes, deletes: deletes.sorted())
        if days.isEmpty && !plan.deletes.isEmpty { return .emptyAnswer(deletion: plan) }
        return .ready(plan)
    }

    /// The state after all of the plan succeeded.
    public func applied(to state: ExportState) -> ExportState {
        var next = state
        for identifier in deletes { next.forget(identifier) }
        for sample in writes { next.record(sample) }
        return next
    }
}
