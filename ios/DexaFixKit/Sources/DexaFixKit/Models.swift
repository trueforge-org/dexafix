import Foundation

/// The answer of GET /api/v1/info.
public struct ServerInfo: Sendable, Equatable, Codable {
    public let product: String
    public let api: Int
    public let features: [String]

    enum CodingKeys: String, CodingKey { case product, api, features }

    public init(product: String, api: Int, features: [String]) {
        self.product = product
        self.api = api
        self.features = features
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        product = try c.decode(String.self, forKey: .product)
        api = try c.decode(Int.self, forKey: .api)
        features = try c.decodeIfPresent([String].self, forKey: .features) ?? []
    }
}

/// The signed-in user (GET /api/v1/me).
public struct Me: Sendable, Equatable, Codable {
    public let id: Int64
    public let username: String
    public let firstName: String
    public let lastName: String
    public let timezone: String
    public let weightUnit: String
    public let heightUnit: String
    public let scope: String

    enum CodingKeys: String, CodingKey {
        case id, username, timezone, scope
        case firstName = "first_name"
        case lastName = "last_name"
        case weightUnit = "weight_unit"
        case heightUnit = "height_unit"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(Int64.self, forKey: .id)
        username = try c.decodeIfPresent(String.self, forKey: .username) ?? ""
        firstName = try c.decodeIfPresent(String.self, forKey: .firstName) ?? ""
        lastName = try c.decodeIfPresent(String.self, forKey: .lastName) ?? ""
        timezone = try c.decodeIfPresent(String.self, forKey: .timezone) ?? ""
        weightUnit = try c.decodeIfPresent(String.self, forKey: .weightUnit) ?? ""
        heightUnit = try c.decodeIfPresent(String.self, forKey: .heightUnit) ?? ""
        scope = try c.decodeIfPresent(String.self, forKey: .scope) ?? ""
    }

    /// The user's time zone; UTC when none is set or it is unknown, as on the server.
    public var timeZone: TimeZone {
        if !timezone.isEmpty, let zone = TimeZone(identifier: timezone) { return zone }
        return TimeZone(secondsFromGMT: 0) ?? .current
    }

    public var weight: WeightUnit { WeightUnit(serverName: weightUnit) }
    public var height: HeightUnit { HeightUnit(serverName: heightUnit) }
}

/// The answer of POST /api/v1/app/token. Its description never shows the token.
public struct TokenResponse: Sendable, Decodable, CustomStringConvertible, CustomReflectable {
    public let token: String
    public let expiresAt: Date?
    public let user: Me

    enum CodingKeys: String, CodingKey {
        case token, user
        case expiresAt = "expires_at"
    }

    public var description: String { "TokenResponse(user: \(user.id))" }
    public var customMirror: Mirror { Mirror(self, children: ["user": user.id]) }
}

public struct DeviceRef: Sendable, Equatable, Codable {
    public let id: String?
    public let model: String?
    public let modelID: Int?

    enum CodingKeys: String, CodingKey {
        case id, model
        case modelID = "model_id"
    }
}

/// A stored scale reading.
public struct ScaleReading: Sendable, Equatable, Codable {
    public var id: Int64
    public var userID: Int64
    public var measuredAt: Date
    public var weightKg: Double?
    public var fatRatioPct: Double?
    public var fatMassKg: Double?
    public var fatFreeMassKg: Double?
    public var muscleMassKg: Double?
    public var hydrationKg: Double?
    public var boneMassKg: Double?
    public var visceralFatIndex: Double?
    public var source: String
    public var method: String
    public var athleteMode: Bool
    public var externalID: String?
    public var device: DeviceRef?
    public var fasted: Bool?
    public var loadedLastDay: Bool?
    public var phase: String?
    public var notes: String?

    enum CodingKeys: String, CodingKey {
        case id, source, method, device, fasted, phase, notes
        case userID = "user_id"
        case measuredAt = "measured_at"
        case weightKg = "weight_kg"
        case fatRatioPct = "fat_ratio_pct"
        case fatMassKg = "fat_mass_kg"
        case fatFreeMassKg = "fat_free_mass_kg"
        case muscleMassKg = "muscle_mass_kg"
        case hydrationKg = "hydration_kg"
        case boneMassKg = "bone_mass_kg"
        case visceralFatIndex = "visceral_fat_index"
        case athleteMode = "athlete_mode"
        case externalID = "external_id"
        case loadedLastDay = "loaded_last_day"
    }

    public init(id: Int64, userID: Int64, measuredAt: Date, weightKg: Double? = nil, fatRatioPct: Double? = nil,
                fatFreeMassKg: Double? = nil, source: String, method: String = "scale", externalID: String? = nil) {
        self.id = id
        self.userID = userID
        self.measuredAt = measuredAt
        self.weightKg = weightKg
        self.fatRatioPct = fatRatioPct
        self.fatFreeMassKg = fatFreeMassKg
        self.source = source
        self.method = method
        self.athleteMode = false
        self.externalID = externalID
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(Int64.self, forKey: .id)
        userID = try c.decodeIfPresent(Int64.self, forKey: .userID) ?? 0
        measuredAt = try c.decode(Date.self, forKey: .measuredAt)
        weightKg = try c.decodeIfPresent(Double.self, forKey: .weightKg)
        fatRatioPct = try c.decodeIfPresent(Double.self, forKey: .fatRatioPct)
        fatMassKg = try c.decodeIfPresent(Double.self, forKey: .fatMassKg)
        fatFreeMassKg = try c.decodeIfPresent(Double.self, forKey: .fatFreeMassKg)
        muscleMassKg = try c.decodeIfPresent(Double.self, forKey: .muscleMassKg)
        hydrationKg = try c.decodeIfPresent(Double.self, forKey: .hydrationKg)
        boneMassKg = try c.decodeIfPresent(Double.self, forKey: .boneMassKg)
        visceralFatIndex = try c.decodeIfPresent(Double.self, forKey: .visceralFatIndex)
        source = try c.decodeIfPresent(String.self, forKey: .source) ?? ""
        method = try c.decodeIfPresent(String.self, forKey: .method) ?? ""
        athleteMode = try c.decodeIfPresent(Bool.self, forKey: .athleteMode) ?? false
        externalID = try c.decodeIfPresent(String.self, forKey: .externalID)
        device = try c.decodeIfPresent(DeviceRef.self, forKey: .device)
        fasted = try c.decodeIfPresent(Bool.self, forKey: .fasted)
        loadedLastDay = try c.decodeIfPresent(Bool.self, forKey: .loadedLastDay)
        phase = try c.decodeIfPresent(String.self, forKey: .phase)
        notes = try c.decodeIfPresent(String.self, forKey: .notes)
    }
}

/// A reading to send. It has only fields the server accepts; nil ones are left out.
public struct NewReading: Sendable, Equatable, Codable {
    public var measuredAt: Date
    public var weightKg: Double?
    public var fatRatioPct: Double?
    public var fatMassKg: Double?
    public var fatFreeMassKg: Double?
    public var muscleMassKg: Double?
    public var hydrationKg: Double?
    public var boneMassKg: Double?
    public var visceralFatIndex: Double?
    public var source: String
    public var method: String
    public var externalID: String?
    public var athleteMode: Bool?
    public var fasted: Bool?
    public var loadedLastDay: Bool?
    public var phase: String?
    public var notes: String?

    enum CodingKeys: String, CodingKey {
        case source, method, fasted, phase, notes
        case measuredAt = "measured_at"
        case weightKg = "weight_kg"
        case fatRatioPct = "fat_ratio_pct"
        case fatMassKg = "fat_mass_kg"
        case fatFreeMassKg = "fat_free_mass_kg"
        case muscleMassKg = "muscle_mass_kg"
        case hydrationKg = "hydration_kg"
        case boneMassKg = "bone_mass_kg"
        case visceralFatIndex = "visceral_fat_index"
        case externalID = "external_id"
        case athleteMode = "athlete_mode"
        case loadedLastDay = "loaded_last_day"
    }

    public init(measuredAt: Date, weightKg: Double? = nil, fatRatioPct: Double? = nil, fatFreeMassKg: Double? = nil,
                source: String = "manual", method: String = "scale", externalID: String? = nil) {
        self.measuredAt = measuredAt
        self.weightKg = weightKg
        self.fatRatioPct = fatRatioPct
        self.fatFreeMassKg = fatFreeMassKg
        self.source = source
        self.method = method
        self.externalID = externalID
    }
}

/// A DEXA scan, stored or to send (leave `id` and `userID` nil to send).
public struct DexaScan: Sendable, Equatable, Codable {
    public var id: Int64?
    public var userID: Int64?
    public var measuredAt: Date
    public var takenAt: Date?
    public var facility: String?
    public var scanner: String?
    public var fasted: Bool?
    public var loadedLastDay: Bool?
    public var phase: String?
    public var weightKg: Double?
    public var fatRatioPct: Double?
    public var fatMassKg: Double?
    public var fatFreeMassKg: Double?
    public var leanMassKg: Double?
    public var boneMassKg: Double?
    public var visceralFatMassKg: Double?
    public var bmdGCm2: Double?
    public var tScore: Double?
    public var zScore: Double?
    public var androidFatPct: Double?
    public var gynoidFatPct: Double?
    public var androidFatMassKg: Double?
    public var gynoidFatMassKg: Double?
    public var notes: String?

    enum CodingKeys: String, CodingKey {
        case id, facility, scanner, fasted, phase, notes
        case userID = "user_id"
        case measuredAt = "measured_at"
        case takenAt = "taken_at"
        case loadedLastDay = "loaded_last_day"
        case weightKg = "weight_kg"
        case fatRatioPct = "fat_ratio_pct"
        case fatMassKg = "fat_mass_kg"
        case fatFreeMassKg = "fat_free_mass_kg"
        case leanMassKg = "lean_mass_kg"
        case boneMassKg = "bone_mass_kg"
        case visceralFatMassKg = "visceral_fat_mass_kg"
        case bmdGCm2 = "bmd_g_cm2"
        case tScore = "t_score"
        case zScore = "z_score"
        case androidFatPct = "android_fat_pct"
        case gynoidFatPct = "gynoid_fat_pct"
        case androidFatMassKg = "android_fat_mass_kg"
        case gynoidFatMassKg = "gynoid_fat_mass_kg"
    }

    public init(measuredAt: Date, weightKg: Double? = nil, fatRatioPct: Double? = nil) {
        self.measuredAt = measuredAt
        self.weightKg = weightKg
        self.fatRatioPct = fatRatioPct
    }

    /// The calendar date of the scan: `measuredAt` is its UTC midnight.
    public var day: Day { Day(measuredAt, in: TimeZone(secondsFromGMT: 0) ?? .current) }
}

/// A group of values an integration returned (named so as not to clash with Foundation.Measurement).
public struct ServerMeasurement: Sendable, Equatable, Codable {
    public let id: Int64
    public let measuredAt: Date
    public let source: String
    public let method: String
    public let kind: String
    public let externalID: String?
    public let values: [String: Double]
    public let device: DeviceRef?
    public let timezone: String?

    enum CodingKeys: String, CodingKey {
        case id, source, method, kind, values, device, timezone
        case measuredAt = "measured_at"
        case externalID = "external_id"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(Int64.self, forKey: .id)
        measuredAt = try c.decode(Date.self, forKey: .measuredAt)
        source = try c.decodeIfPresent(String.self, forKey: .source) ?? ""
        method = try c.decodeIfPresent(String.self, forKey: .method) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? "other"
        externalID = try c.decodeIfPresent(String.self, forKey: .externalID)
        values = try c.decodeIfPresent([String: Double].self, forKey: .values) ?? [:]
        device = try c.decodeIfPresent(DeviceRef.self, forKey: .device)
        timezone = try c.decodeIfPresent(String.self, forKey: .timezone)
    }
}

/// GET and PUT /api/v1/users/{id}/settings.
public struct UserSettings: Sendable, Equatable, Codable {
    public var athleteDefault: Bool
    public var methodRanking: [String]
    public var weightSmoothing: Bool?
    public var dexaCalibration: Bool?

    enum CodingKeys: String, CodingKey {
        case athleteDefault = "athlete_default"
        case methodRanking = "method_ranking"
        case weightSmoothing = "weight_smoothing"
        case dexaCalibration = "dexa_calibration"
    }

    public init(athleteDefault: Bool, methodRanking: [String], weightSmoothing: Bool? = nil, dexaCalibration: Bool? = nil) {
        self.athleteDefault = athleteDefault
        self.methodRanking = methodRanking
        self.weightSmoothing = weightSmoothing
        self.dexaCalibration = dexaCalibration
    }
}
