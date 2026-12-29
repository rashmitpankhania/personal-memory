import Foundation

struct ServerSettings {
    var serverURL: URL
    var token: String

    private static let serverURLAccount = "server_url"
    private static let tokenAccount = "api_token"

    static func load() -> ServerSettings? {
        guard let raw = Keychain.read(serverURLAccount),
              let url = URL(string: raw),
              let token = Keychain.read(tokenAccount),
              !token.isEmpty
        else { return nil }
        return ServerSettings(serverURL: url, token: token)
    }

    func save() throws {
        try Keychain.write(serverURL.absoluteString, for: Self.serverURLAccount)
        try Keychain.write(token, for: Self.tokenAccount)
    }

    func request(path: String, queryItems: [URLQueryItem] = []) -> URLRequest {
        var url = serverURL.appending(path: path)
        if !queryItems.isEmpty {
            url.append(queryItems: queryItems)
        }
        var request = URLRequest(url: url)
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        return request
    }
}
