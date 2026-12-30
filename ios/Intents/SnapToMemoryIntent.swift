import AppIntents

struct SnapToMemoryIntent: AppIntent {
    static let title: LocalizedStringResource = "Snap to Memory"
    static let openAppWhenRun = true

    @MainActor
    func perform() async throws -> some IntentResult {
        SnapRequest.handler?()
        return .result()
    }
}

@MainActor
enum SnapRequest {
    static var handler: (() -> Void)?
}
