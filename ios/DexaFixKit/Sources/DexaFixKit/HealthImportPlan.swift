import Foundation

/// A sample read from Apple Health.
public struct ImportSample: Sendable, Equatable {
    public let uuid: String
    public let type: HealthType
    /// kg, or a fraction from 0 to 1 for body fat, as HealthKit gives it.
    public let value: Double
    public let date: Date
    public let sourceBundleID: String
    /// Written by this app.
    public let isOurs: Bool

    public init(uuid: String, type: HealthType, value: Double, date: Date, sourceBundleID: String, isOurs: Bool) {
        self.uuid = uuid
        self.type = type
        self.value = value
        self.date = date
        self.sourceBundleID = sourceBundleID
        self.isOurs = isOurs
    }
}

public struct HealthImportPlan: Sendable, Equatable {
    public static let source = "applehealth"
    /// Body fat and lean mass within this time of a weight belong to it.
    public static let joinWindow: TimeInterval = 60

    public enum SkipReason: String, Sendable, Equatable {
        case ours
        case sourceNotChosen
        case dayHasOtherSource
        case alreadyUploaded
        case noWeight
        case implausible
    }

    public struct Skipped: Sendable, Equatable {
        public let uuid: String
        public let reason: SkipReason
    }

    public let uploads: [NewReading]
    public let skipped: [Skipped]
    /// Server reading ids whose Health sample was deleted.
    public let deletions: [Int64]

    /// `samples` must hold every sample around the new ones (the other values of a weigh-in may
    /// arrive later than its weight), and `existing` every server reading of the same period.
    public static func make(
        samples: [ImportSample], chosenSources: Set<String>, existing: [ScaleReading],
        deletedUUIDs: [String], timeZone: TimeZone, now: Date
    ) -> HealthImportPlan {
        var skipped: [Skipped] = []
        var otherDays = Set<Day>()
        var mine: [String: ScaleReading] = [:]
        for reading in existing {
            if reading.source == source {
                if let id = reading.externalID { mine[id.uppercased()] = reading }
            } else {
                otherDays.insert(Day(reading.measuredAt, in: timeZone))
            }
        }
        let deleted = Set(deletedUUIDs.map { $0.uppercased() })

        var usable: [ImportSample] = []
        for sample in samples.sorted(by: { ($0.date, $0.uuid) < ($1.date, $1.uuid) }) {
            if deleted.contains(sample.uuid.uppercased()) { continue }
            if sample.isOurs {
                skipped.append(Skipped(uuid: sample.uuid, reason: .ours))
            } else if !chosenSources.contains(sample.sourceBundleID) {
                skipped.append(Skipped(uuid: sample.uuid, reason: .sourceNotChosen))
            } else if !plausible(sample, now: now) {
                skipped.append(Skipped(uuid: sample.uuid, reason: .implausible))
            } else {
                usable.append(sample)
            }
        }

        let weights = usable.filter { $0.type == .weight }
        var others = usable.filter { $0.type != .weight }

        func take(_ type: HealthType, near weight: ImportSample) -> ImportSample? {
            var best: Int?
            var bestGap = joinWindow
            for (index, sample) in others.enumerated()
            where sample.type == type && sample.sourceBundleID == weight.sourceBundleID {
                let gap = abs(sample.date.timeIntervalSince(weight.date))
                if gap <= bestGap {
                    best = index
                    bestGap = gap
                }
            }
            guard let best else { return nil }
            return others.remove(at: best)
        }

        var uploads: [NewReading] = []
        for weight in weights {
            let fat = take(.bodyFat, near: weight)
            let lean = take(.leanBodyMass, near: weight)
            if otherDays.contains(Day(weight.date, in: timeZone)) {
                skipped.append(Skipped(uuid: weight.uuid, reason: .dayHasOtherSource))
                continue
            }
            var reading = NewReading(measuredAt: weight.date, weightKg: weight.value, source: source,
                                     method: "scale", externalID: weight.uuid)
            if let fat { reading.fatRatioPct = (fat.value * 10000).rounded() / 100 }
            reading.fatFreeMassKg = lean?.value
            if let stored = mine[weight.uuid.uppercased()], adds(nothingTo: stored, reading) {
                skipped.append(Skipped(uuid: weight.uuid, reason: .alreadyUploaded))
                continue
            }
            uploads.append(reading)
        }
        for sample in others {
            skipped.append(Skipped(uuid: sample.uuid, reason: .noWeight))
        }

        let deletions = mine.filter { deleted.contains($0.key) }.map { $0.value.id }.sorted()
        return HealthImportPlan(uploads: uploads, skipped: skipped, deletions: deletions)
    }

    private static func plausible(_ sample: ImportSample, now: Date) -> Bool {
        // 1900-01-01 to tomorrow, as the server checks.
        if sample.date.timeIntervalSince1970 < -2_208_988_800 { return false }
        if sample.date > now.addingTimeInterval(86400) { return false }
        switch sample.type {
        case .weight: return sample.value >= 0.1 && sample.value <= 1000
        case .bodyFat: return sample.value >= 0 && sample.value <= 1
        case .leanBodyMass: return sample.value >= 0 && sample.value <= 1000
        }
    }

    private static func adds(nothingTo stored: ScaleReading, _ reading: NewReading) -> Bool {
        func same(_ new: Double?, _ old: Double?) -> Bool {
            guard let new else { return true }
            guard let old else { return false }
            return abs(new - old) < 0.005
        }
        return same(reading.weightKg, stored.weightKg)
            && same(reading.fatRatioPct, stored.fatRatioPct)
            && same(reading.fatFreeMassKg, stored.fatFreeMassKg)
    }
}
