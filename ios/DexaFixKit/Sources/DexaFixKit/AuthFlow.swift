import Foundation

enum URLText {
    private static let unreserved = Set("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~".utf8)

    /// Percent-encodes everything but the unreserved characters.
    static func encode(_ text: String) -> String {
        let hex = Array("0123456789ABCDEF")
        var out = ""
        for byte in text.utf8 {
            if unreserved.contains(byte) {
                out.append(Character(Unicode.Scalar(byte)))
            } else {
                out.append("%")
                out.append(hex[Int(byte >> 4)])
                out.append(hex[Int(byte & 0x0f)])
            }
        }
        return out
    }

    static func query(_ items: [(String, String)]) -> String {
        if items.isEmpty { return "" }
        return "?" + items.map { "\($0.0)=\(encode($0.1))" }.joined(separator: "&")
    }
}

func base64URL(_ data: Data) -> String {
    data.base64EncodedString()
        .replacingOccurrences(of: "+", with: "-")
        .replacingOccurrences(of: "/", with: "_")
        .replacingOccurrences(of: "=", with: "")
}

private func randomBytes(_ count: Int) -> Data {
    var generator = SystemRandomNumberGenerator()
    var bytes = [UInt8]()
    for _ in 0..<count { bytes.append(UInt8.random(in: UInt8.min...UInt8.max, using: &generator)) }
    return Data(bytes)
}

/// A PKCE pair (RFC 7636, method S256).
public struct PKCE: Sendable, Equatable {
    public let verifier: String
    public var challenge: String { PKCE.challenge(for: verifier) }

    /// A new random verifier of 43 characters.
    public init() {
        verifier = base64URL(randomBytes(32))
    }

    /// A stored verifier, for example after the app was restarted during the sign-in.
    public init(verifier: String) {
        self.verifier = verifier
    }

    public static func challenge(for verifier: String) -> String {
        base64URL(sha256Digest(Data(verifier.utf8)))
    }
}

/// The pages the app opens in a browser.
public enum AppLinks {
    /// A random state of 32 characters.
    public static func newState() -> String {
        base64URL(randomBytes(24))
    }

    /// The device name as the server accepts it: 1 to 64 characters without control characters.
    public static func cleanDeviceName(_ name: String) -> String {
        var out = String.UnicodeScalarView()
        var count = 0
        for scalar in name.unicodeScalars where scalar.properties.generalCategory != .control {
            if count == 64 { break }
            out.append(scalar)
            count += 1
        }
        let cleaned = String(out).trimmingCharacters(in: .whitespaces)
        return cleaned.isEmpty ? "iPhone" : cleaned
    }

    public static func authorizeURL(server: ServerAddress, challenge: String, state: String, device: String) -> URL? {
        let query = URLText.query([("challenge", challenge), ("state", state), ("device", cleanDeviceName(device))])
        return URL(string: server.origin + "/app/authorize" + query)
    }

}

/// What the answer of the sign-in page means.
public enum AppCallback: Sendable, Equatable {
    case signedIn(code: String)
    case signInRefused

    public enum ParseError: Error, Equatable, Sendable {
        /// Not a link the app knows.
        case unknown
        /// Not the answer to the sign-in that is under way.
        case wrongState
    }

    /// `expectedState` is the state of the sign-in under way.
    public static func parse(_ url: URL, expectedState: String) throws -> AppCallback {
        guard let parts = URLComponents(url: url, resolvingAgainstBaseURL: false),
              parts.scheme?.lowercased() == "dexafix", parts.host == "signed-in",
              parts.user == nil, parts.password == nil, parts.port == nil, parts.path.isEmpty
        else { throw ParseError.unknown }

        var query: [String: String] = [:]
        for item in parts.queryItems ?? [] {
            if query[item.name] != nil { throw ParseError.unknown }
            query[item.name] = item.value ?? ""
        }

        guard !expectedState.isEmpty, query["state"] == expectedState else { throw ParseError.wrongState }
        if let error = query["error"] {
            if error == "access_denied" && query["code"] == nil { return .signInRefused }
            throw ParseError.unknown
        }
        guard let code = query["code"], !code.isEmpty else { throw ParseError.unknown }
        return .signedIn(code: code)
    }
}
