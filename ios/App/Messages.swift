import DexaFixKit
import Foundation

/// What the person reads when something went wrong.
enum Messages {
    static func text(for error: APIError) -> String {
        switch error {
        case .signedOut: return "You are signed out. Sign in again."
        case .forbidden: return "The server does not allow this for the app."
        case .notFound: return "The server does not have what the app asked for. Is it up to date?"
        case .invalid(let message): return "The server refused: \(message)"
        case .tooManyRequests: return "Too many attempts. Wait a while and try again."
        case .serverUnavailable: return "The server has a problem. Try again later."
        case .offline: return "The server cannot be reached. Check the address and your connection."
        case .insecureConnection:
            return "The connection is not secure: the phone does not trust the server's certificate. " +
                "For your own certificate authority, install and trust it in the iPhone's settings."
        case .notDexaFix: return "This is not a DexaFix server that supports the app."
        case .decoding: return "The server's answer could not be read. Is the app up to date?"
        }
    }

    static func text(for error: ServerAddress.ParseError) -> String {
        switch error {
        case .empty: return "Enter the address of your DexaFix server."
        case .invalid: return "This is not a server address."
        case .insecure: return "The address must use https."
        case .credentials: return "Leave the user name and password out of the address."
        case .pathOrQuery: return "Enter only the server, without a path: for example dexafix.example.com."
        }
    }

    static func names(_ types: [HealthType]) -> String {
        types.map { $0.title.lowercased() }.joined(separator: ", ")
    }

    static func text(for result: SyncResult) -> String {
        switch result {
        case .synced(let written, let deleted, let denied):
            var text = written == 0 && deleted == 0 ? "Up to date." : "\(written) written, \(deleted) removed."
            if !denied.isEmpty {
                text += " Health does not allow writing \(names(denied)): change this in the Health app, " +
                    "under Sharing, Apps, DexaFix."
            }
            return text
        case .needsConfirmation(let count):
            return "The server has no estimates. \(count) samples in Health were left as they are."
        case .signedOut: return "Signed out."
        case .locked: return "The phone was locked. The sync will be tried again."
        case .healthUnavailable: return "Apple Health is not available on this device."
        case .failed(let message): return message
        }
    }
}
