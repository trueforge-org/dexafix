/// One estimated value of a day.
public struct EstimateValue: Sendable, Equatable, Codable {
    public let value: Double
    /// "measured", "interpolated", "held" or "dexa".
    public let origin: String
    public let raw: Double?
    public let method: String?
    public let athleteMode: Bool?
    public let corrected: Bool?
    public let sd: Double?
    public let scan: Double?

    enum CodingKeys: String, CodingKey {
        case value, origin, raw, method, corrected, sd, scan
        case athleteMode = "athlete_mode"
    }

    public init(value: Double, origin: String = "measured", sd: Double? = nil, scan: Double? = nil) {
        self.value = value
        self.origin = origin
        self.raw = nil
        self.method = nil
        self.athleteMode = nil
        self.corrected = nil
        self.sd = sd
        self.scan = scan
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        value = try c.decode(Double.self, forKey: .value)
        origin = try c.decodeIfPresent(String.self, forKey: .origin) ?? ""
        raw = try c.decodeIfPresent(Double.self, forKey: .raw)
        method = try c.decodeIfPresent(String.self, forKey: .method)
        athleteMode = try c.decodeIfPresent(Bool.self, forKey: .athleteMode)
        corrected = try c.decodeIfPresent(Bool.self, forKey: .corrected)
        sd = try c.decodeIfPresent(Double.self, forKey: .sd)
        scan = try c.decodeIfPresent(Double.self, forKey: .scan)
    }
}

public struct EstimateDay: Sendable, Equatable, Codable {
    public let date: Day
    /// By field key, such as "weight_kg" or "fat_free_mass_kg".
    public let values: [String: EstimateValue]

    public init(date: Day, values: [String: EstimateValue]) {
        self.date = date
        self.values = values
    }
}

/// GET /api/v1/users/{id}/estimates. Days are newest first.
public struct Estimates: Sendable, Equatable, Codable {
    public let days: [EstimateDay]

    enum CodingKeys: String, CodingKey { case days }

    public init(days: [EstimateDay]) {
        self.days = days
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        days = try c.decodeIfPresent([EstimateDay].self, forKey: .days) ?? []
    }
}
