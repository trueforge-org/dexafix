import Foundation

/// A calendar day, without a time or a time zone.
public struct Day: Sendable, Hashable, Comparable, Codable, CustomStringConvertible {
    public let year: Int
    public let month: Int
    public let day: Int

    public init(year: Int, month: Int, day: Int) {
        self.year = year
        self.month = month
        self.day = day
    }

    /// Reads "YYYY-MM-DD", also at the start of a longer text such as "2026-03-01T00:00:00Z".
    public init?(_ text: String) {
        let head = Array(text.utf8.prefix(10))
        guard head.count == 10, head[4] == 45, head[7] == 45,
              let year = RFC3339.number(head, 0, 4),
              let month = RFC3339.number(head, 5, 2),
              let day = RFC3339.number(head, 8, 2),
              month >= 1, month <= 12, day >= 1, day <= 31
        else { return nil }
        self.init(year: year, month: month, day: day)
    }

    /// The day a moment falls on in a time zone.
    public init(_ date: Date, in timeZone: TimeZone) {
        let seconds = date.timeIntervalSince1970 + Double(timeZone.secondsFromGMT(for: date))
        self.init(epochDays: Int((seconds / 86400).rounded(.down)))
    }

    /// Days since 1970-01-01 (proleptic Gregorian calendar).
    public var epochDays: Int {
        let y = month <= 2 ? year - 1 : year
        let era = (y >= 0 ? y : y - 399) / 400
        let yoe = y - era * 400
        let mp = (month + 9) % 12
        let doy = (153 * mp + 2) / 5 + day - 1
        let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy
        return era * 146097 + doe - 719468
    }

    public init(epochDays: Int) {
        let z = epochDays + 719468
        let era = (z >= 0 ? z : z - 146096) / 146097
        let doe = z - era * 146097
        let yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365
        let doy = doe - (365 * yoe + yoe / 4 - yoe / 100)
        let mp = (5 * doy + 2) / 153
        let d = doy - (153 * mp + 2) / 5 + 1
        let m = mp < 10 ? mp + 3 : mp - 9
        self.init(year: yoe + era * 400 + (m <= 2 ? 1 : 0), month: m, day: d)
    }

    public func adding(days: Int) -> Day {
        Day(epochDays: epochDays + days)
    }

    /// 12:00 on this day in a time zone.
    public func noon(in timeZone: TimeZone) -> Date {
        let utcNoon = Double(epochDays) * 86400 + 43200
        var guess = Date(timeIntervalSince1970: utcNoon)
        for _ in 0..<2 {
            guess = Date(timeIntervalSince1970: utcNoon - Double(timeZone.secondsFromGMT(for: guess)))
        }
        return guess
    }

    public var description: String {
        "\(RFC3339.pad(year, 4))-\(RFC3339.pad(month, 2))-\(RFC3339.pad(day, 2))"
    }

    public static func < (lhs: Day, rhs: Day) -> Bool {
        (lhs.year, lhs.month, lhs.day) < (rhs.year, rhs.month, rhs.day)
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        let text = try container.decode(String.self)
        guard let parsed = Day(text) else {
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "not a date")
        }
        self = parsed
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        try container.encode(description)
    }
}
