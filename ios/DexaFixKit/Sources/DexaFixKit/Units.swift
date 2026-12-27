import Foundation

/// Why a typed number is refused.
public enum NumberError: Error, Equatable, Sendable {
    case notANumber
    case thousandsSeparators
}

/// Reads a number with a decimal point or comma, as the server does.
public func parseTypedNumber(_ text: String) throws -> Double {
    let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
    if trimmed.filter({ $0 == "." || $0 == "," }).count > 1 { throw NumberError.thousandsSeparators }
    guard let value = Double(trimmed.replacingOccurrences(of: ",", with: ".")), value.isFinite else {
        throw NumberError.notANumber
    }
    return value
}

/// The unit of the body weight (pkg/shared/units). Stored values are always kg.
public enum WeightUnit: String, Sendable, Codable, CaseIterable {
    case kilogram = "kg"
    case pound = "lb"
    case stone = "st"

    public static let kgPerPound = 0.45359237
    public static let poundsPerStone = 14.0

    /// Anything unknown, also "", is kilograms.
    public init(serverName: String) {
        self = WeightUnit(rawValue: serverName) ?? .kilogram
    }

    /// The unit of body masses, changes and spreads: stone is for the body weight only.
    public var mass: WeightUnit {
        self == .kilogram ? .kilogram : .pound
    }

    /// From kg to the unit of `mass`, without rounding.
    public func fromKg(_ kg: Double) -> Double {
        mass == .pound ? kg / WeightUnit.kgPerPound : kg
    }

    /// From the unit of `mass` to kg, without rounding.
    public func toKg(_ value: Double) -> Double {
        mass == .pound ? value * WeightUnit.kgPerPound : value
    }

    /// "83.95" or "185.1" without the unit; for stone "13 st 3.1 lb". `decimals` is for kg only.
    public func body(_ kg: Double, decimals: Int = 1) -> String {
        switch self {
        case .pound:
            return String(format: "%.1f", fromKg(kg))
        case .stone:
            let split = WeightUnit.splitStone(kg)
            return "\(split.stones) st " + String(format: "%.1f", split.pounds) + " lb"
        case .kilogram:
            return String(format: "%.*f", Int32(decimals), kg)
        }
    }

    /// The unit to write after `body`; stone has none.
    public var bodyUnit: String {
        self == .stone ? "" : mass.rawValue
    }

    /// A body weight with its unit.
    public func bodyText(_ kg: Double, decimals: Int = 1) -> String {
        self == .stone ? body(kg) : "\(body(kg, decimals: decimals)) \(bodyUnit)"
    }

    /// A body mass (lean mass, fat mass, a spread) with its unit: stone users see pounds.
    public func massText(_ kg: Double, decimals: Int = 1) -> String {
        mass.bodyText(kg, decimals: decimals)
    }

    public static func splitStone(_ kg: Double) -> (stones: Int, pounds: Double) {
        let total = (kg / kgPerPound * 10).rounded() / 10
        let stones = Int(total / poundsPerStone)
        let pounds = ((total - Double(stones) * poundsPerStone) * 10).rounded() / 10
        return (stones, pounds)
    }

    public static func joinStone(stones: Double, pounds: Double) -> Double {
        (stones * poundsPerStone + pounds) * kgPerPound
    }

    /// Reads a mass typed in the unit of `mass`, in kg. For a stone weight use `joinStone`.
    public func parseMass(_ text: String) throws -> Double {
        toKg(try parseTypedNumber(text))
    }
}

/// The unit of the height. Stored values are always cm.
public enum HeightUnit: String, Sendable, Codable, CaseIterable {
    case centimetre = "cm"
    case footInch = "ft"

    public static let cmPerInch = 2.54
    public static let inchesPerFoot = 12.0

    public init(serverName: String) {
        self = serverName == "ft" ? .footInch : .centimetre
    }

    public static func splitFeet(_ cm: Double) -> (feet: Int, inches: Double) {
        let total = (cm / cmPerInch * 10).rounded() / 10
        let feet = Int(total / inchesPerFoot)
        let inches = ((total - Double(feet) * inchesPerFoot) * 10).rounded() / 10
        return (feet, inches)
    }

    public static func joinFeet(feet: Double, inches: Double) -> Double {
        (feet * inchesPerFoot + inches) * cmPerInch
    }

    /// "180 cm" or "5 ft 10.9 in".
    public func text(_ cm: Double) -> String {
        switch self {
        case .centimetre:
            return HeightUnit.short(cm) + " cm"
        case .footInch:
            let split = HeightUnit.splitFeet(cm)
            return "\(split.feet) ft \(HeightUnit.short(split.inches)) in"
        }
    }

    private static func short(_ value: Double) -> String {
        let rounded = (value * 10).rounded() / 10
        return rounded == rounded.rounded() ? String(format: "%.0f", rounded) : String(format: "%.1f", rounded)
    }
}
