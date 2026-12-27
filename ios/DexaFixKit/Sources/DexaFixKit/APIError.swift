import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// What can go wrong with a call. No case carries the token or a request.
public enum APIError: Error, Equatable, Sendable, CustomStringConvertible {
    /// 401: forget the token.
    case signedOut
    case forbidden
    case notFound
    /// The server refused what was sent; the text is its own.
    case invalid(String)
    case tooManyRequests
    case serverUnavailable
    case offline
    /// The connection could not be made secure, for example an untrusted certificate.
    case insecureConnection
    case notDexaFix
    case decoding

    public var description: String {
        switch self {
        case .signedOut: return "signed out"
        case .forbidden: return "not allowed"
        case .notFound: return "not found"
        case .invalid(let message): return message
        case .tooManyRequests: return "too many requests"
        case .serverUnavailable: return "the server is not available"
        case .offline: return "no connection to the server"
        case .insecureConnection: return "the connection is not secure"
        case .notDexaFix: return "this is not a DexaFix server"
        case .decoding: return "the server's answer could not be read"
        }
    }

    private struct Body: Decodable { let error: String }

    static func from(status: Int, body: Data) -> APIError {
        switch status {
        case 401: return .signedOut
        case 403: return .forbidden
        case 404: return .notFound
        case 400, 409, 413, 415, 422:
            let message = (try? JSONDecoder().decode(Body.self, from: body))?.error
            return .invalid(message ?? "the server refused the request")
        case 429: return .tooManyRequests
        case 500...599: return .serverUnavailable
        default: return .notDexaFix
        }
    }

    /// The error to report for a failure of the transport.
    static func transport(_ error: Error) -> Error {
        if error is APIError || error is CancellationError { return error }
        var code: Int?
        if let urlError = error as? URLError {
            code = urlError.code.rawValue
        } else if (error as NSError).domain == NSURLErrorDomain {
            code = (error as NSError).code
        }
        if let code {
            if code == -999 { return CancellationError() }
            if code <= -1200 && code >= -1206 { return APIError.insecureConnection }
        }
        return APIError.offline
    }
}
