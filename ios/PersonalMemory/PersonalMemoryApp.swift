import SwiftUI

@main
struct PersonalMemoryApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate

    var body: some Scene {
        WindowGroup {
            RootView()
        }
    }
}

struct RootView: View {
    @ObservedObject private var router = AppRouter.shared

    var body: some View {
        TabView(selection: $router.selectedTab) {
            MemoryView()
                .tabItem { Label("Memory", systemImage: "magnifyingglass") }
                .tag(AppTab.memory)
            QuickCaptureView()
                .tabItem { Label("Add", systemImage: "square.and.pencil") }
                .tag(AppTab.add)
            SettingsView()
                .tabItem { Label("Settings", systemImage: "gearshape") }
                .tag(AppTab.settings)
        }
    }
}

struct SettingsView: View {
    @State private var serverURL = ""
    @State private var token = ""
    @State private var status: String?

    var body: some View {
        NavigationStack {
            Form {
                Section("Server") {
                    TextField("http://192.168.1.10:8080", text: $serverURL)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    SecureField("API token", text: $token)
                }
                Section {
                    Button("Save", action: save)
                    Button("Test connection") {
                        Task { await testConnection() }
                    }
                }
                if let status {
                    Section {
                        Text(status)
                    }
                }
                Section("How to use") {
                    Text("Share text, links, photos, or files from any app and choose “Save to Memory”.")
                }
            }
            .navigationTitle("Personal Memory")
            .onAppear(perform: load)
        }
    }

    private func load() {
        guard let settings = ServerSettings.load() else { return }
        serverURL = settings.serverURL.absoluteString
        token = settings.token
    }

    private func save() {
        let trimmed = serverURL.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let url = URL(string: trimmed),
              let scheme = url.scheme?.lowercased(),
              scheme == "http" || scheme == "https",
              url.host() != nil
        else {
            status = "Enter a full URL such as http://192.168.1.10:8080"
            return
        }

        let trimmedToken = token.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedToken.isEmpty else {
            status = "Enter the API token"
            return
        }

        do {
            try ServerSettings(serverURL: url, token: trimmedToken).save()
            status = "Saved"
        } catch {
            status = error.localizedDescription
        }
    }

    private func testConnection() async {
        guard let settings = ServerSettings.load() else {
            status = "Save the server URL and token first"
            return
        }

        let request = settings.request(path: "api/captures", queryItems: [URLQueryItem(name: "limit", value: "1")])
        do {
            let (_, response) = try await URLSession.shared.data(for: request)
            switch (response as? HTTPURLResponse)?.statusCode {
            case 200:
                status = "Connected"
            case 401:
                status = "Server rejected the token"
            case let code:
                status = "Server answered \(code.map { "\($0)" } ?? "nothing")"
            }
        } catch {
            status = error.localizedDescription
        }
    }
}
