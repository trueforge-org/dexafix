import BackgroundTasks
import SwiftUI

@main
struct DexaFixApp: App {
    @State private var model = AppModel(dependencies: .live())
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        let model = self.model
        return WindowGroup {
            RootView(model: model)
                .task { await model.start() }
        }
        .onChange(of: scenePhase) { _, phase in
            switch phase {
            case .active:
                Task { await model.syncNow() }
            case .background:
                BackgroundRefresh.schedule()
            default:
                break
            }
        }
        .backgroundTask(.appRefresh(BackgroundRefresh.identifier)) {
            BackgroundRefresh.schedule()
            await model.syncNow()
        }
    }
}

/// The background refresh named in Info.plist. iOS decides when, and whether, it runs.
enum BackgroundRefresh {
    static var identifier: String {
        "\(Bundle.main.bundleIdentifier ?? "org.trueforge.dexafix").sync"
    }

    static func schedule() {
        let request = BGAppRefreshTaskRequest(identifier: identifier)
        request.earliestBeginDate = Date(timeIntervalSinceNow: 4 * 3600)
        // Fails in the simulator and when the person switched background refresh off; the app
        // then syncs when it is opened.
        try? BGTaskScheduler.shared.submit(request)
    }
}
