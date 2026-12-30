import AppIntents
import SwiftUI
import UIKit

enum AppTab: Hashable {
    case memory
    case add
    case settings
}

@MainActor
final class AppRouter: ObservableObject {
    static let shared = AppRouter()

    @Published var selectedTab: AppTab = .memory
    @Published var cameraRequested = false

    func openCamera() {
        selectedTab = .add
        cameraRequested = true
    }
}

enum QuickAction {
    static let snapType = "snap"

    @MainActor
    @discardableResult
    static func handle(_ item: UIApplicationShortcutItem) -> Bool {
        guard item.type == snapType else { return false }
        AppRouter.shared.openCamera()
        return true
    }
}

final class AppDelegate: NSObject, UIApplicationDelegate {
    func application(_ application: UIApplication, didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        SnapRequest.handler = { AppRouter.shared.openCamera() }
        return true
    }

    func application(_ application: UIApplication, configurationForConnecting connectingSceneSession: UISceneSession, options: UIScene.ConnectionOptions) -> UISceneConfiguration {
        if let item = options.shortcutItem {
            QuickAction.handle(item)
        }
        let configuration = UISceneConfiguration(name: nil, sessionRole: connectingSceneSession.role)
        configuration.delegateClass = SceneDelegate.self
        return configuration
    }
}

final class SceneDelegate: NSObject, UIWindowSceneDelegate {
    func windowScene(_ windowScene: UIWindowScene, performActionFor shortcutItem: UIApplicationShortcutItem, completionHandler: @escaping (Bool) -> Void) {
        completionHandler(QuickAction.handle(shortcutItem))
    }
}

struct MemoryShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: SnapToMemoryIntent(),
            phrases: [
                "Snap to \(.applicationName)",
                "Take a photo with \(.applicationName)",
            ],
            shortTitle: "Snap",
            systemImageName: "camera"
        )
    }
}
