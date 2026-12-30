import SwiftUI
import UIKit

@objc(ShareViewController)
final class ShareViewController: UIViewController {
    private let model = ShareModel()

    override func viewDidLoad() {
        super.viewDidLoad()

        model.onFinish = { [weak self] in
            self?.extensionContext?.completeRequest(returningItems: nil)
        }
        model.onCancel = { [weak self] in
            self?.extensionContext?.cancelRequest(withError: CocoaError(.userCancelled))
        }

        let host = UIHostingController(rootView: ShareView(model: model))
        addChild(host)
        host.view.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(host.view)
        NSLayoutConstraint.activate([
            host.view.topAnchor.constraint(equalTo: view.topAnchor),
            host.view.bottomAnchor.constraint(equalTo: view.bottomAnchor),
            host.view.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            host.view.trailingAnchor.constraint(equalTo: view.trailingAnchor),
        ])
        host.didMove(toParent: self)

        let items = extensionContext?.inputItems.compactMap { $0 as? NSExtensionItem } ?? []
        model.start(items: items)
    }
}

@MainActor
final class ShareModel: ObservableObject {
    enum Phase {
        case loading
        case uploading
        case done
        case failed(String)
    }

    @Published private(set) var phase: Phase = .loading
    @Published private(set) var canRetry = false

    var onFinish: (() -> Void)?
    var onCancel: (() -> Void)?

    private var payload: SharePayload?
    private let idempotencyKey = UUID().uuidString
    private let capturedAt = Date()

    func start(items: [NSExtensionItem]) {
        Task {
            do {
                payload = try await SharePayload.load(from: items)
                await upload()
            } catch {
                phase = .failed(error.localizedDescription)
            }
        }
    }

    func retry() {
        Task { await upload() }
    }

    func cancel() {
        payload?.cleanUp()
        onCancel?()
    }

    private func upload() async {
        guard let payload else { return }
        guard let settings = ServerSettings.load() else {
            phase = .failed(ShareError.notConfigured.localizedDescription)
            canRetry = true
            return
        }

        phase = .uploading
        canRetry = false
        do {
            var fields: [(String, String)] = [("source", "ios_share"), ("captured_at", Timestamp.string(capturedAt))]
            if let text = payload.text { fields.append(("text", text)) }
            if let url = payload.url { fields.append(("url", url.absoluteString)) }
            try await APIClient(settings: settings).createCapture(fields: fields, files: payload.files, idempotencyKey: idempotencyKey, workDirectory: payload.directory)
            phase = .done
            payload.cleanUp()
            try? await Task.sleep(for: .milliseconds(600))
            onFinish?()
        } catch {
            phase = .failed(error.localizedDescription)
            canRetry = true
        }
    }
}

struct ShareView: View {
    @ObservedObject var model: ShareModel

    var body: some View {
        NavigationStack {
            VStack(spacing: 16) {
                switch model.phase {
                case .loading:
                    ProgressView("Reading shared items…")
                case .uploading:
                    ProgressView("Saving to Memory…")
                case .done:
                    Label("Saved", systemImage: "checkmark.circle.fill")
                        .font(.title2)
                        .foregroundStyle(.green)
                case let .failed(message):
                    Label("Not saved", systemImage: "exclamationmark.triangle.fill")
                        .font(.title2)
                        .foregroundStyle(.orange)
                    Text(message)
                        .multilineTextAlignment(.center)
                        .foregroundStyle(.secondary)
                    if model.canRetry {
                        Button("Try again") { model.retry() }
                            .buttonStyle(.borderedProminent)
                    }
                }
            }
            .padding()
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .navigationTitle("Save to Memory")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { model.cancel() }
                }
            }
        }
    }
}
