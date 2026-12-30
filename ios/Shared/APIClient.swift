import Foundation

struct CaptureFile: Decodable, Identifiable, Hashable {
    let id: String
    let fileName: String
    let mediaType: String
    let sizeBytes: Int64
    let extractionStatus: String
    let extractor: String?
}

struct Capture: Decodable, Identifiable, Hashable {
    let id: String
    let source: String
    let text: String?
    let url: String?
    let capturedAt: Date
    let receivedAt: Date
    let files: [CaptureFile]
}

struct SearchHit: Decodable, Identifiable, Hashable {
    let capture: Capture
    let matchedFile: String?
    let snippet: String

    var id: String { capture.id }
}

struct CapturePage: Decodable {
    let items: [Capture]
    let nextBefore: String?
}

struct UploadFile {
    let url: URL
    let fileName: String
    let mimeType: String
}

struct APIClient {
    let settings: ServerSettings

    func recent(before: String? = nil) async throws -> CapturePage {
        var query = [URLQueryItem(name: "limit", value: "30")]
        if let before {
            query.append(URLQueryItem(name: "before", value: before))
        }
        return try await get("api/captures", query: query)
    }

    func search(_ text: String) async throws -> [SearchHit] {
        let response: SearchResponse = try await get("api/search", query: [URLQueryItem(name: "q", value: text)])
        return response.items
    }

    func download(_ file: CaptureFile, into directory: URL) async throws -> URL {
        let (temporary, response) = try await URLSession.shared.download(for: settings.request(path: "api/files/\(file.id)/content"))
        try Self.check(response, data: nil)

        let destination = directory.appending(path: Self.safeFileName(file.fileName))
        try? FileManager.default.removeItem(at: destination)
        try FileManager.default.moveItem(at: temporary, to: destination)
        return destination
    }

    func createCapture(fields: [(String, String)], files: [UploadFile], idempotencyKey: String, workDirectory: URL) async throws {
        let boundary = "pm-\(UUID().uuidString)"
        let bodyURL = workDirectory.appending(path: "body-\(UUID().uuidString).multipart")
        defer { try? FileManager.default.removeItem(at: bodyURL) }

        try MultipartBody.write(to: bodyURL, boundary: boundary, fields: fields, files: files)

        var request = settings.request(path: "api/captures")
        request.httpMethod = "POST"
        request.timeoutInterval = 120
        request.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")
        request.setValue(idempotencyKey, forHTTPHeaderField: "Idempotency-Key")

        let (data, response) = try await URLSession.shared.upload(for: request, fromFile: bodyURL)
        try Self.check(response, data: data)
    }

    private func get<T: Decodable>(_ path: String, query: [URLQueryItem]) async throws -> T {
        let (data, response) = try await URLSession.shared.data(for: settings.request(path: path, queryItems: query))
        try Self.check(response, data: data)
        return try Self.decoder.decode(T.self, from: data)
    }

    private static func check(_ response: URLResponse, data: Data?) throws {
        guard let http = response as? HTTPURLResponse else { throw APIError.invalidResponse }
        guard (200..<300).contains(http.statusCode) else {
            let message = data.flatMap { try? JSONDecoder().decode(ErrorBody.self, from: $0) }?.error
            throw APIError.server(status: http.statusCode, message: message)
        }
    }

    private static func safeFileName(_ name: String) -> String {
        let cleaned = name
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: ":", with: "_")
        return cleaned.isEmpty || cleaned == "." || cleaned == ".." ? "file" : cleaned
    }

    private static let decoder: JSONDecoder = {
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        decoder.dateDecodingStrategy = .custom { decoder in
            let raw = try decoder.singleValueContainer().decode(String.self)
            if let date = Timestamp.parse(raw) {
                return date
            }
            throw DecodingError.dataCorrupted(.init(codingPath: decoder.codingPath, debugDescription: "Invalid date \(raw)"))
        }
        return decoder
    }()
}

private struct SearchResponse: Decodable {
    let items: [SearchHit]
}

private struct ErrorBody: Decodable {
    let error: String
}

enum APIError: LocalizedError {
    case invalidResponse
    case server(status: Int, message: String?)

    var errorDescription: String? {
        switch self {
        case .invalidResponse:
            return "The server sent an invalid response."
        case .server(401, _):
            return "The server rejected the API token. Check it in Settings."
        case let .server(status, message):
            return message.map { "Server error \(status): \($0)" } ?? "Server error \(status)."
        }
    }
}

enum Timestamp {
    static func string(_ date: Date) -> String {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter.string(from: date)
    }

    static func parse(_ raw: String) -> Date? {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let date = formatter.date(from: raw) {
            return date
        }
        formatter.formatOptions = [.withInternetDateTime]
        return formatter.date(from: raw)
    }
}

enum MultipartBody {
    static func write(to url: URL, boundary: String, fields: [(String, String)], files: [UploadFile]) throws {
        guard FileManager.default.createFile(atPath: url.path, contents: nil) else {
            throw CocoaError(.fileWriteUnknown)
        }
        let out = try FileHandle(forWritingTo: url)
        defer { try? out.close() }

        func put(_ string: String) throws {
            try out.write(contentsOf: Data(string.utf8))
        }

        for (name, value) in fields {
            try put("--\(boundary)\r\nContent-Disposition: form-data; name=\"\(name)\"\r\n\r\n")
            try put(value)
            try put("\r\n")
        }

        for file in files {
            try put("--\(boundary)\r\n")
            try put("Content-Disposition: form-data; name=\"file\"; filename=\"\(quoted(file.fileName))\"\r\n")
            try put("Content-Type: \(file.mimeType)\r\n\r\n")

            let input = try FileHandle(forReadingFrom: file.url)
            defer { try? input.close() }
            while let chunk = try input.read(upToCount: 1 << 20), !chunk.isEmpty {
                try out.write(contentsOf: chunk)
            }
            try put("\r\n")
        }

        try put("--\(boundary)--\r\n")
    }

    private static func quoted(_ name: String) -> String {
        name
            .replacingOccurrences(of: "\\", with: "_")
            .replacingOccurrences(of: "\"", with: "_")
            .replacingOccurrences(of: "\r", with: "")
            .replacingOccurrences(of: "\n", with: "")
    }
}
