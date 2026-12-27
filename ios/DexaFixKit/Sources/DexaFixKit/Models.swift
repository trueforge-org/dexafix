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
