import SwiftUI

struct QuickCaptureView: View {
    @State private var text = ""
    @State private var link = ""
    @State private var saving = false
    @State private var status: String?
    @State private var idempotencyKey = UUID().uuidString
    @FocusState private var editorFocused: Bool

    private var isEmpty: Bool {
        text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && link.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("Note") {
                    TextEditor(text: $text)
                        .frame(minHeight: 160)
                        .focused($editorFocused)
                }
                Section("Link (optional)") {
                    TextField("https://…", text: $link)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                Section {
                    Button(saving ? "Saving…" : "Save") {
                        Task { await save() }
                    }
                    .disabled(saving || isEmpty)
                }
                if let status {
                    Section {
                        Text(status)
                    }
                }
            }
            .navigationTitle("Add")
            .onAppear { editorFocused = true }
        }
    }

    private func save() async {
        guard let settings = ServerSettings.load() else {
            status = "Enter the server and token in Settings first."
            return
        }

        var fields: [(String, String)] = [("source", "ios_app"), ("captured_at", Timestamp.string(Date()))]
        if !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            fields.append(("text", text))
        }
        let trimmedLink = link.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedLink.isEmpty {
            fields.append(("url", trimmedLink))
        }

        saving = true
        defer { saving = false }
        do {
            let directory = FileManager.default.temporaryDirectory.appending(path: "note-\(idempotencyKey)")
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            defer { try? FileManager.default.removeItem(at: directory) }

            try await APIClient(settings: settings).createCapture(fields: fields, files: [], idempotencyKey: idempotencyKey, workDirectory: directory)
            text = ""
            link = ""
            idempotencyKey = UUID().uuidString
            status = "Saved"
        } catch {
            status = error.localizedDescription
        }
    }
}
