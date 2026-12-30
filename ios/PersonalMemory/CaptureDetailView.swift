import QuickLook
import SwiftUI

struct CaptureDetailView: View {
    let capture: Capture

    @State private var previewURL: URL?
    @State private var openingFileID: String?
    @State private var errorMessage: String?

    var body: some View {
        List {
            Section {
                LabeledContent("Saved", value: capture.receivedAt.formatted(date: .abbreviated, time: .shortened))
                LabeledContent("Shared on device", value: capture.capturedAt.formatted(date: .abbreviated, time: .shortened))
                LabeledContent("Source", value: SourceLabel.text(capture.source))
            }

            if let text = capture.text {
                Section("Text") {
                    Text(text).textSelection(.enabled)
                }
            }

            if let raw = capture.url, let url = URL(string: raw) {
                Section("Link") {
                    Link(raw, destination: url)
                }
            }

            if !capture.files.isEmpty {
                Section("Files") {
                    ForEach(capture.files) { file in
                        Button {
                            Task { await open(file) }
                        } label: {
                            HStack {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(file.fileName)
                                    Text("\(ByteCountFormatter.string(fromByteCount: file.sizeBytes, countStyle: .file)) · \(ExtractionLabel.text(file))")
                                        .font(.caption)
                                        .foregroundStyle(.secondary)
                                }
                                Spacer()
                                if openingFileID == file.id {
                                    ProgressView()
                                }
                            }
                        }
                        .disabled(openingFileID != nil)
                    }
                }
            }

            if let errorMessage {
                Section {
                    Text(errorMessage).foregroundStyle(.red)
                }
            }
        }
        .navigationTitle("Capture")
        .navigationBarTitleDisplayMode(.inline)
        .quickLookPreview($previewURL)
    }

    private func open(_ file: CaptureFile) async {
        guard let settings = ServerSettings.load() else {
            errorMessage = "Enter the server and token in Settings first."
            return
        }

        openingFileID = file.id
        defer { openingFileID = nil }
        do {
            let directory = FileManager.default.temporaryDirectory.appending(path: "files-\(file.id)")
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            previewURL = try await APIClient(settings: settings).download(file, into: directory)
            errorMessage = nil
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
