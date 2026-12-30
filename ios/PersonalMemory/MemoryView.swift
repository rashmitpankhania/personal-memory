import SwiftUI

struct MemoryView: View {
    @State private var query = ""
    @State private var recent: [Capture] = []
    @State private var hits: [SearchHit] = []
    @State private var searching = false
    @State private var errorMessage: String?

    private var trimmedQuery: String {
        query.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        NavigationStack {
            List {
                if let errorMessage {
                    Section {
                        Text(errorMessage).foregroundStyle(.red)
                    }
                }

                if trimmedQuery.isEmpty {
                    Section("Recent") {
                        ForEach(recent) { capture in
                            NavigationLink(value: capture) {
                                CaptureRow(capture: capture, hit: nil)
                            }
                        }
                    }
                } else {
                    Section(hits.isEmpty && !searching ? "No results" : "Results") {
                        ForEach(hits) { hit in
                            NavigationLink(value: hit.capture) {
                                CaptureRow(capture: hit.capture, hit: hit)
                            }
                        }
                    }
                }
            }
            .navigationTitle("Memory")
            .navigationDestination(for: Capture.self) { capture in
                CaptureDetailView(capture: capture)
            }
            .searchable(text: $query, prompt: "Search notes, files, screenshots")
            .overlay {
                if searching && hits.isEmpty {
                    ProgressView()
                }
            }
            .task { await loadRecent() }
            .task(id: query) { await search() }
            .refreshable {
                await loadRecent()
                await search()
            }
        }
    }

    private func client() -> APIClient? {
        guard let settings = ServerSettings.load() else {
            errorMessage = "Enter the server and token in Settings first."
            return nil
        }
        return APIClient(settings: settings)
    }

    private func loadRecent() async {
        guard let client = client() else { return }
        do {
            recent = try await client.recent().items
            errorMessage = nil
        } catch {
            if !isCancellation(error) {
                errorMessage = error.localizedDescription
            }
        }
    }

    private func search() async {
        let text = trimmedQuery
        guard !text.isEmpty else {
            hits = []
            return
        }

        try? await Task.sleep(for: .milliseconds(300))
        guard !Task.isCancelled, let client = client() else { return }

        searching = true
        defer { searching = false }
        do {
            hits = try await client.search(text)
            errorMessage = nil
        } catch {
            if !isCancellation(error) {
                errorMessage = error.localizedDescription
            }
        }
    }

    private func isCancellation(_ error: Error) -> Bool {
        error is CancellationError || (error as? URLError)?.code == .cancelled
    }
}

struct CaptureRow: View {
    let capture: Capture
    let hit: SearchHit?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Text(SourceLabel.text(capture.source))
                    .font(.caption2)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(.quaternary, in: Capsule())
                Text(capture.receivedAt.formatted(date: .abbreviated, time: .shortened))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }

            if let hit {
                if let file = hit.matchedFile {
                    Label(file, systemImage: "doc.text.magnifyingglass")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Text(Highlight.attributed(hit.snippet))
                    .lineLimit(3)
            } else if let text = capture.text {
                Text(text).lineLimit(3)
            }

            if let url = capture.url {
                Text(url)
                    .font(.caption)
                    .foregroundStyle(.blue)
                    .lineLimit(1)
            }

            if !capture.files.isEmpty {
                Label(capture.files.map(\.fileName).joined(separator: ", "), systemImage: "paperclip")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
        }
        .padding(.vertical, 2)
    }
}

enum Highlight {
    private static let start = Character(Unicode.Scalar(UInt32(0xE000))!)
    private static let stop = Character(Unicode.Scalar(UInt32(0xE001))!)

    static func attributed(_ snippet: String) -> AttributedString {
        var result = AttributedString()
        var rest = Substring(snippet)

        while let open = rest.firstIndex(of: start) {
            result += AttributedString(String(rest[..<open]))
            let markedStart = rest.index(after: open)
            let close = rest[markedStart...].firstIndex(of: stop) ?? rest.endIndex

            var marked = AttributedString(String(rest[markedStart..<close]))
            marked.backgroundColor = .yellow.opacity(0.4)
            marked.inlinePresentationIntent = .stronglyEmphasized
            result += marked

            rest = close < rest.endIndex ? rest[rest.index(after: close)...] : Substring()
        }

        result += AttributedString(String(rest))
        return result
    }
}

enum SourceLabel {
    static func text(_ source: String) -> String {
        switch source {
        case "ios_share": return "Shared"
        case "ios_app": return "iPhone app"
        case "web": return "Web"
        default: return "API"
        }
    }
}

enum ExtractionLabel {
    static func text(_ file: CaptureFile) -> String {
        switch file.extractionStatus {
        case "pending": return "reading text…"
        case "succeeded": return file.extractor == "tesseract_ocr" ? "text read by OCR" : "text searchable"
        case "empty": return "no text found"
        case "failed": return "text extraction failed"
        default: return "no text extraction yet"
        }
    }
}
