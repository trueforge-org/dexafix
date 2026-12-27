/// The address of a DexaFix server: a scheme, a host and a port, nothing else.
public struct ServerAddress: Sendable, Hashable, Codable, CustomStringConvertible {
    public enum ParseError: Error, Equatable, Sendable {
        case empty
        case invalid
        case insecure
        case credentials
        case pathOrQuery
    }

    public let scheme: String
    /// Lower case, without the brackets of an IPv6 address.
    public let host: String
    /// Nil for the default port of the scheme.
    public let port: Int?

    /// Parses what a person typed. Without a scheme it is https. http is accepted for a loopback
    /// host only.
    public init(_ text: String) throws {
        var rest = Substring(text)
        while let first = rest.first, first.isWhitespace { rest = rest.dropFirst() }
        while let last = rest.last, last.isWhitespace { rest = rest.dropLast() }
        if rest.isEmpty { throw ParseError.empty }

        var scheme = "https"
        let all = String(rest)
        let parts = all.split(separator: "/", maxSplits: 2, omittingEmptySubsequences: false)
        if parts.count == 3, parts[0].hasSuffix(":"), parts[1].isEmpty {
            scheme = String(parts[0].dropLast()).lowercased()
            rest = parts[2]
        }
        if scheme != "https" && scheme != "http" { throw ParseError.invalid }

        let end = rest.firstIndex(where: { $0 == "/" || $0 == "?" || $0 == "#" }) ?? rest.endIndex
        let authority = rest[rest.startIndex..<end]
        let tail = rest[end...]
        if authority.contains("@") { throw ParseError.credentials }
        if !(tail.isEmpty || tail == "/") { throw ParseError.pathOrQuery }

        var host = ""
        var portText: Substring?
        if authority.hasPrefix("[") {
            guard let close = authority.firstIndex(of: "]") else { throw ParseError.invalid }
            host = String(authority[authority.index(after: authority.startIndex)..<close]).lowercased()
            let after = authority[authority.index(after: close)...]
            if !after.isEmpty {
                if !after.hasPrefix(":") { throw ParseError.invalid }
                portText = after.dropFirst()
            }
            if !host.contains(":") || !host.allSatisfy({ $0.isHexDigit || $0 == ":" || $0 == "." }) {
                throw ParseError.invalid
            }
        } else {
            let pieces = authority.split(separator: ":", omittingEmptySubsequences: false)
            if pieces.count > 2 { throw ParseError.invalid }
            host = pieces.first.map { String($0).lowercased() } ?? ""
            if pieces.count == 2 { portText = pieces[1] }
            let allowed = host.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "." || $0 == "-" || $0 == "_") }
            if host.isEmpty || !allowed { throw ParseError.invalid }
        }

        var port: Int?
        if let portText, !portText.isEmpty {
            guard portText.allSatisfy({ $0.isASCII && $0.isNumber }), let number = Int(portText),
                  number > 0, number <= 65535
            else { throw ParseError.invalid }
            if number != (scheme == "https" ? 443 : 80) { port = number }
        }
        if scheme == "http" && !ServerAddress.isLoopback(host) { throw ParseError.insecure }

        self.scheme = scheme
        self.host = host
        self.port = port
    }

    static func isLoopback(_ host: String) -> Bool {
        if host == "localhost" || host == "::1" { return true }
        let octets = host.split(separator: ".", omittingEmptySubsequences: false)
        return octets.count == 4 && octets[0] == "127" && octets.allSatisfy { UInt8($0) != nil }
    }

    /// "https://host" or "https://host:port".
    public var origin: String {
        let name = host.contains(":") ? "[\(host)]" : host
        if let port { return "\(scheme)://\(name):\(port)" }
        return "\(scheme)://\(name)"
    }

    public var description: String { origin }

    public init(from decoder: Decoder) throws {
        let text = try decoder.singleValueContainer().decode(String.self)
        try self.init(text)
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        try container.encode(origin)
    }
}
