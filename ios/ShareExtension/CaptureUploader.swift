import Foundation

struct CaptureUploader {
    let settings: ServerSettings

    func upload(_ payload: SharePayload, idempotencyKey: String, capturedAt: Date) async throws {
        let boundary = "pm-\(UUID().uuidString)"
        let bodyURL = payload.directory.appending(path: "body-\(UUID().uuidString).multipart")
        defer { try? FileManager.default.removeItem(at: bodyURL) }

        var fields = [("source", "ios_share"), ("captured_at", Self.timestamp(capturedAt))]
        if let text = payload.text { fields.append(("text", text)) }
        if let url = payload.url { fields.append(("url", url.absoluteString)) }

        try MultipartBody.write(to: bodyURL, boundary: boundary, fields: fields, files: payload.files)

        var request = settings.request(path: "api/captures")
        request.httpMethod = "POST"
        request.timeoutInterval = 120
        request.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")
        request.setValue(idempotencyKey, forHTTPHeaderField: "Idempotency-Key")

        let (data, response) = try await URLSession.shared.upload(for: request, fromFile: bodyURL)
        guard let http = response as? HTTPURLResponse else { throw UploadError.invalidResponse }
        guard (200..<300).contains(http.statusCode) else {
            let message = (try? JSONDecoder().decode(ErrorBody.self, from: data))?.error
            throw UploadError.server(status: http.statusCode, message: message)
        }
    }

    private static func timestamp(_ date: Date) -> String {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter.string(from: date)
    }
}

private struct ErrorBody: Decodable {
    let error: String
}

enum UploadError: LocalizedError {
    case invalidResponse
    case server(status: Int, message: String?)

    var errorDescription: String? {
        switch self {
        case .invalidResponse:
            return "The server sent an invalid response."
        case .server(401, _):
            return "The server rejected the API token. Check it in the Memory app."
        case let .server(status, message):
            return message.map { "Server error \(status): \($0)" } ?? "Server error \(status)."
        }
    }
}

enum MultipartBody {
    static func write(to url: URL, boundary: String, fields: [(String, String)], files: [SharePayload.StagedFile]) throws {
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
