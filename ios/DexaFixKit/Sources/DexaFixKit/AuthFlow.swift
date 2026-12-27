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

    public static func scalesURL(server: ServerAddress, challenge: String) -> URL? {
        URL(string: server.origin + "/app/scales" + URLText.query([("challenge", challenge)]))
    }
}

/// An invitation for the phone as a bridge. `json` is what the bridge core takes.
public struct BridgeInvitation: Sendable, Equatable {
    public let json: String
    public let server: ServerAddress
    /// Unix seconds, when the server said.
    public let expiresAt: Int64?
}

/// What a dexafix:// link means.
public enum AppCallback: Sendable, Equatable {
    case signedIn(code: String)
    case signInRefused
    case pair(BridgeInvitation)

    public enum ParseError: Error, Equatable, Sendable {
        /// Not one of the links the app knows.
        case unknown
        /// Not the answer to the sign-in that is under way.
        case wrongState
        case invalidInvitation
        /// An invitation for another server than the one the app is signed in to.
        case wrongServer
    }

    /// `expectedState` is the state of the sign-in under way (nil when there is none) and `server`
    /// the server the app uses.
    public static func parse(_ url: URL, expectedState: String?, server: ServerAddress) throws -> AppCallback {
        guard let parts = URLComponents(url: url, resolvingAgainstBaseURL: false),
              parts.scheme?.lowercased() == "dexafix",
              parts.user == nil, parts.password == nil, parts.port == nil,
              parts.path.isEmpty, let host = parts.host
        else { throw ParseError.unknown }

        var query: [String: String] = [:]
        for item in parts.queryItems ?? [] {
            if query[item.name] != nil { throw ParseError.unknown }
            query[item.name] = item.value ?? ""
        }

        switch host {
        case "signed-in":
            guard let expectedState, !expectedState.isEmpty, query["state"] == expectedState else {
                throw ParseError.wrongState
            }
            if let error = query["error"] {
                if error == "access_denied" && query["code"] == nil { return .signInRefused }
                throw ParseError.unknown
            }
            guard let code = query["code"], !code.isEmpty else { throw ParseError.unknown }
            return .signedIn(code: code)
        case "pair":
            guard let json = query["invitation"] else { throw ParseError.invalidInvitation }
            return .pair(try invitation(json, server: server))
        default:
            throw ParseError.unknown
        }
    }

    private struct RawInvitation: Decodable {
        let version: Int
        let server: String
        let token: String
        let expiresAt: Int64?
        let type: String
    }

    private static func invitation(_ json: String, server: ServerAddress) throws -> BridgeInvitation {
        guard let raw = try? JSONDecoder().decode(RawInvitation.self, from: Data(json.utf8)),
              raw.version == 1, !raw.token.isEmpty, raw.type == "dexafix",
              let invited = try? ServerAddress(raw.server)
        else { throw ParseError.invalidInvitation }
        if invited != server { throw ParseError.wrongServer }
        return BridgeInvitation(json: json, server: invited, expiresAt: raw.expiresAt)
    }
}
