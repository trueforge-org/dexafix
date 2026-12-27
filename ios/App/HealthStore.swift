import DexaFixKit
import Foundation
import HealthKit

enum HealthWriteError: Error, Equatable {
    /// The phone is locked: Health's database cannot be opened.
    case locked
    case denied
    case unavailable
    case failed(String)
}

/// Writing to Apple Health. Nothing here reads health data.
protocol HealthWriting: Sendable {
    var isAvailable: Bool { get }
    func requestWriteAccess(_ types: Set<HealthType>) async throws
    func canWrite(_ type: HealthType) -> Bool
    func save(_ samples: [ExportSample]) async throws
    /// Deletes our own samples with these sync identifiers.
    func delete(identifiers: [String], type: HealthType) async throws
    /// Deletes all of our own samples of a kind.
    func deleteAll(type: HealthType) async throws
}

extension HealthType {
    var title: String {
        switch self {
        case .weight: return "Weight"
        case .bodyFat: return "Body fat percentage"
        case .leanBodyMass: return "Lean body mass"
        }
    }
}

final class HealthKitWriter: HealthWriting, @unchecked Sendable {
    /// Marks our samples as estimates of DexaFix.
    static let estimateKey = "DexaFixEstimate"

    private let store = HKHealthStore()

    var isAvailable: Bool { HKHealthStore.isHealthDataAvailable() }

    private func quantityType(_ type: HealthType) -> HKQuantityType {
        switch type {
        case .weight: return HKQuantityType(.bodyMass)
        case .bodyFat: return HKQuantityType(.bodyFatPercentage)
        case .leanBodyMass: return HKQuantityType(.leanBodyMass)
        }
    }

    private func unit(_ type: HealthType) -> HKUnit {
        type == .bodyFat ? HKUnit.percent() : HKUnit.gramUnit(with: .kilo)
    }

    func requestWriteAccess(_ types: Set<HealthType>) async throws {
        guard isAvailable else { throw HealthWriteError.unavailable }
        let share: Set<HKSampleType> = Set(types.map { quantityType($0) as HKSampleType })
        do {
            try await store.requestAuthorization(toShare: share, read: Set<HKObjectType>())
        } catch {
            throw mapped(error)
        }
    }

    func canWrite(_ type: HealthType) -> Bool {
        isAvailable && store.authorizationStatus(for: quantityType(type)) == .sharingAuthorized
    }

    func save(_ samples: [ExportSample]) async throws {
        let objects: [HKObject] = samples.map { sample -> HKObject in
            let metadata: [String: Any] = [
                HKMetadataKeySyncIdentifier: sample.identifier,
                HKMetadataKeySyncVersion: sample.version,
                HKMetadataKeyWasUserEntered: false,
                HealthKitWriter.estimateKey: true,
            ]
            return HKQuantitySample(
                type: quantityType(sample.type),
                quantity: HKQuantity(unit: unit(sample.type), doubleValue: sample.value),
                start: sample.date, end: sample.date, metadata: metadata
            )
        }
        do {
            try await store.save(objects)
        } catch {
            throw mapped(error)
        }
    }

    func delete(identifiers: [String], type: HealthType) async throws {
        let wanted = HKQuery.predicateForObjects(withMetadataKey: HKMetadataKeySyncIdentifier, allowedValues: identifiers)
        let ours = HKQuery.predicateForObjects(from: HKSource.default())
        try await delete(type, NSCompoundPredicate(andPredicateWithSubpredicates: [ours, wanted]))
    }

    func deleteAll(type: HealthType) async throws {
        try await delete(type, HKQuery.predicateForObjects(from: HKSource.default()))
    }

    private func delete(_ type: HealthType, _ predicate: NSPredicate) async throws {
        do {
            _ = try await store.deleteObjects(of: quantityType(type), predicate: predicate)
        } catch {
            // Nothing to delete is not a failure.
            if (error as? HKError)?.code == .errorNoData { return }
            throw mapped(error)
        }
    }

    private func mapped(_ error: Error) -> HealthWriteError {
        guard let health = error as? HKError else { return .failed(error.localizedDescription) }
        switch health.code {
        case .errorDatabaseInaccessible: return .locked
        case .errorAuthorizationDenied, .errorAuthorizationNotDetermined: return .denied
        case .errorHealthDataUnavailable: return .unavailable
        default: return .failed(health.localizedDescription)
        }
    }
}
