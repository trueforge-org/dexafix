import Foundation

/// RFC 3339 times, with or without fractional seconds.
public enum RFC3339 {
    static func number(_ bytes: [UInt8], _ start: Int, _ count: Int) -> Int? {
        if start + count > bytes.count { return nil }
        var value = 0
        for i in start..<(start + count) {
            let byte = bytes[i]
            if byte < 48 || byte > 57 { return nil }
            value = value * 10 + Int(byte - 48)
        }
        return value
    }

    static func pad(_ value: Int, _ width: Int) -> String {
        let text = String(value)
        if text.count >= width { return text }
        return String(repeating: "0", count: width - text.count) + text
    }

    public static func date(from text: String) -> Date? {
        let b = Array(text.utf8)
        // 2026-03-01T08:30:00Z is the shortest form.
        guard b.count >= 20, b[10] == 84 || b[10] == 116 || b[10] == 32, b[13] == 58, b[16] == 58,
              let day = Day(text),
              let hour = number(b, 11, 2), let minute = number(b, 14, 2), let second = number(b, 17, 2),
              hour < 24, minute < 60, second <= 60
        else { return nil }
        var index = 19
        var fraction = 0.0
        if index < b.count, b[index] == 46 {
            index += 1
            var scale = 0.1
            var digits = 0
            while index < b.count, b[index] >= 48, b[index] <= 57 {
                fraction += Double(b[index] - 48) * scale
                scale /= 10
                index += 1
                digits += 1
            }
            if digits == 0 { return nil }
        }
        if index >= b.count { return nil }
        var offset = 0
        if b[index] == 90 || b[index] == 122 {
            index += 1
        } else if b[index] == 43 || b[index] == 45 {
            guard index + 6 <= b.count, b[index + 3] == 58,
                  let h = number(b, index + 1, 2), let m = number(b, index + 4, 2)
            else { return nil }
            offset = (h * 3600 + m * 60) * (b[index] == 45 ? -1 : 1)
            index += 6
        } else {
            return nil
        }
        if index != b.count { return nil }
        let whole = day.epochDays * 86400 + hour * 3600 + minute * 60 + second - offset
        return Date(timeIntervalSince1970: Double(whole) + fraction)
    }

    /// In UTC, with milliseconds only when there are any.
    public static func string(from date: Date) -> String {
        let millis = Int((date.timeIntervalSince1970 * 1000).rounded())
        var seconds = millis / 1000
        var rest = millis % 1000
        if rest < 0 {
            rest += 1000
            seconds -= 1
        }
        var days = seconds / 86400
        var inDay = seconds % 86400
        if inDay < 0 {
            inDay += 86400
            days -= 1
        }
        let fraction = rest == 0 ? "" : "." + pad(rest, 3)
        let time = "\(pad(inDay / 3600, 2)):\(pad(inDay / 60 % 60, 2)):\(pad(inDay % 60, 2))"
        return "\(Day(epochDays: days))T\(time)\(fraction)Z"
    }
}

/// The JSON coders of the API: RFC 3339 dates.
public enum DexaJSON {
    public static func decoder() -> JSONDecoder {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .custom { decoder in
            let container = try decoder.singleValueContainer()
            let text = try container.decode(String.self)
            guard let date = RFC3339.date(from: text) else {
                throw DecodingError.dataCorruptedError(in: container, debugDescription: "not an RFC 3339 time")
            }
            return date
        }
        return decoder
    }

    public static func encoder() -> JSONEncoder {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .custom { date, encoder in
            var container = encoder.singleValueContainer()
            try container.encode(RFC3339.string(from: date))
        }
        encoder.outputFormatting = [.sortedKeys]
        return encoder
    }
}
