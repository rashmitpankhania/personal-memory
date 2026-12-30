import SwiftUI

struct QuickCaptureView: View {
    @ObservedObject private var router = AppRouter.shared
    @State private var text = ""
    @State private var link = ""
    @State private var pendingPhoto: Data?
    @State private var showCamera = false
    @State private var saving = false
    @State private var status: String?
    @State private var idempotencyKey = UUID().uuidString
    @FocusState private var editorFocused: Bool

    private var hasContent: Bool {
        pendingPhoto != nil
            || !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            || !link.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("Note") {
                    TextEditor(text: $text)
                        .frame(minHeight: 140)
                        .focused($editorFocused)
                }
                Section("Link (optional)") {
                    TextField("https://…", text: $link)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                if pendingPhoto != nil {
                    Section {
                        Label("Photo not saved yet", systemImage: "photo")
                        Button("Discard photo", role: .destructive) {
                            pendingPhoto = nil
                            idempotencyKey = UUID().uuidString
                        }
                        .disabled(saving)
                    }
                }
                Section {
                    if CameraPicker.isAvailable {
                        Button {
                            editorFocused = false
                            showCamera = true
                        } label: {
                            Label("Take photo", systemImage: "camera")
                        }
                        .disabled(saving)
                    }
                    Button(saveTitle) {
                        Task { await save() }
                    }
                    .disabled(saving || !hasContent)
                }
                if let status {
                    Section {
                        Text(status)
                    }
                }
            }
            .navigationTitle("Add")
            .onAppear(perform: openCameraIfRequested)
            .onChange(of: router.cameraRequested) { _, _ in
                openCameraIfRequested()
            }
            .fullScreenCover(isPresented: $showCamera) {
                CameraPicker(
                    onImage: { image in
                        pendingPhoto = image.uprightJPEGData()
                        idempotencyKey = UUID().uuidString
                        Task { await save() }
                    },
                    onClose: { showCamera = false }
                )
                .ignoresSafeArea()
            }
        }
    }

    private func openCameraIfRequested() {
        guard router.cameraRequested else { return }
        router.cameraRequested = false
        guard CameraPicker.isAvailable, !saving else { return }
        editorFocused = false
        showCamera = true
    }

    private var saveTitle: String {
        if saving { return "Saving…" }
        return pendingPhoto != nil ? "Retry saving" : "Save"
    }

    private func save() async {
        guard let settings = ServerSettings.load() else {
            status = "Enter the server and token in Settings first."
            return
        }
        guard hasContent, !saving else { return }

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

            var files: [UploadFile] = []
            if let photo = pendingPhoto {
                let photoURL = directory.appending(path: "photo.jpg")
                try photo.write(to: photoURL)
                files.append(UploadFile(url: photoURL, fileName: Self.photoFileName(), mimeType: "image/jpeg"))
            }

            try await APIClient(settings: settings).createCapture(fields: fields, files: files, idempotencyKey: idempotencyKey, workDirectory: directory)
            text = ""
            link = ""
            pendingPhoto = nil
            idempotencyKey = UUID().uuidString
            status = files.isEmpty ? "Saved" : "Photo saved"
        } catch {
            status = error.localizedDescription
        }
    }

    private static func photoFileName() -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyy-MM-dd 'at' HH.mm.ss"
        return "Photo \(formatter.string(from: Date())).jpg"
    }
}
