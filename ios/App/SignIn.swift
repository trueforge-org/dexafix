import AuthenticationServices
import DexaFixKit
import os
import UIKit

enum SignInError: Error, Equatable {
    case cancelled
    case failed
}

/// Shows the server's sign-in page and returns the link it ends with.
@MainActor
protocol WebAuthenticating {
    func authenticate(url: URL, callbackScheme: String) async throws -> URL
}

/// Resumes a continuation once, whoever comes first: a session that fails to start may also call its
/// completion handler, and resuming twice would crash.
private final class Once: Sendable {
    private let waiting: OSAllocatedUnfairLock<CheckedContinuation<URL, Error>?>

    init(_ continuation: CheckedContinuation<URL, Error>) {
        waiting = OSAllocatedUnfairLock(initialState: continuation)
    }

    func resume(_ result: Result<URL, SignInError>) {
        let continuation = waiting.withLock { stored in
            defer { stored = nil }
            return stored
        }
        continuation?.resume(with: result.mapError { $0 as Error })
    }
}

/// The system's browser sheet. It shares Safari's sessions, so passkeys and existing sign-ins work.
@MainActor
final class BrowserSignIn: NSObject, WebAuthenticating, ASWebAuthenticationPresentationContextProviding {
    private var session: ASWebAuthenticationSession?

    func authenticate(url: URL, callbackScheme: String) async throws -> URL {
        defer { session = nil }
        return try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<URL, Error>) in
            let once = Once(continuation)
            // Sendable: the system may call this off the main thread.
            let finished: @Sendable (URL?, Error?) -> Void = { url, error in
                if let url {
                    once.resume(.success(url))
                } else if (error as? ASWebAuthenticationSessionError)?.code == .canceledLogin {
                    once.resume(.failure(.cancelled))
                } else {
                    once.resume(.failure(.failed))
                }
            }
            let new = ASWebAuthenticationSession(url: url, callbackURLScheme: callbackScheme, completionHandler: finished)
            new.presentationContextProvider = self
            new.prefersEphemeralWebBrowserSession = false
            session = new
            if !new.start() { once.resume(.failure(.failed)) }
        }
    }

    nonisolated func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
        MainActor.assumeIsolated {
            let windows = UIApplication.shared.connectedScenes
                .compactMap { $0 as? UIWindowScene }
                .flatMap { $0.windows }
            return windows.first { $0.isKeyWindow } ?? windows.first ?? ASPresentationAnchor()
        }
    }
}
