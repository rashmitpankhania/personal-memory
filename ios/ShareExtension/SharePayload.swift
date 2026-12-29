import Foundation
import UIKit
import UniformTypeIdentifiers

struct SharePayload {
    struct StagedFile {
        let url: URL
        let fileName: String
        let mimeType: String
    }

    var text: String?
    var url: URL?
    var files: [StagedFile] = []
    let directory: URL

    static func load(from items: [NSExtensionItem]) async throws -> SharePayload {
        let directory = FileManager.default.temporaryDirectory.appending(path: "share-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)

        var payload = SharePayload(directory: directory)
        var texts: [String] = []

        do {
            for item in items {
                for provider in item.attachments ?? [] {
                    if let url = try await loadWebURL(provider) {
                        payload.url = payload.url ?? url
                    } else if let text = try await loadText(provider) {
                        texts.append(text)
                    } else if let file = try await stageFile(provider, in: directory) {
                        payload.files.append(file)
                    }
                }
                if texts.isEmpty, let content = item.attributedContentText?.string, !content.isEmpty {
                    texts.append(content)
                }
            }
        } catch {
            payload.cleanUp()
            throw error
        }

        payload.text = texts.isEmpty ? nil : texts.joined(separator: "\n\n")
        guard payload.text != nil || payload.url != nil || !payload.files.isEmpty else {
            payload.cleanUp()
            throw ShareError.nothingToSave
        }
        return payload
    }

    func cleanUp() {
        try? FileManager.default.removeItem(at: directory)
    }

    private static func loadWebURL(_ provider: NSItemProvider) async throws -> URL? {
        guard provider.hasItemConformingToTypeIdentifier(UTType.url.identifier),
              !provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier)
        else { return nil }

        let item = try await provider.loadItem(forTypeIdentifier: UTType.url.identifier, options: nil)
        let url: URL?
        switch item {
        case let value as URL:
            url = value
        case let data as Data:
            url = URL(dataRepresentation: data, relativeTo: nil)
        case let string as String:
            url = URL(string: string)
        default:
            url = nil
        }

        guard let url, let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https" else {
            return nil
        }
        return url
    }

    private static func loadText(_ provider: NSItemProvider) async throws -> String? {
        guard provider.hasItemConformingToTypeIdentifier(UTType.plainText.identifier),
              !provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier)
        else { return nil }

        let item = try await provider.loadItem(forTypeIdentifier: UTType.plainText.identifier, options: nil)
        switch item {
        case let string as String:
            return string
        case let data as Data:
            return String(data: data, encoding: .utf8)
        default:
            return nil
        }
    }

    private static func stageFile(_ provider: NSItemProvider, in directory: URL) async throws -> StagedFile? {
        let typeIdentifier = provider.registeredTypeIdentifiers.first { identifier in
            guard let type = UTType(identifier) else { return false }
            return type.conforms(to: .data) && !type.conforms(to: .url)
        }
        if let typeIdentifier,
           let staged = try? await copyFileRepresentation(provider, typeIdentifier: typeIdentifier, into: directory) {
            return staged
        }
        if provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier),
           let staged = try await copyFileURL(provider, into: directory) {
            return staged
        }
        if provider.canLoadObject(ofClass: UIImage.self) {
            return try await stageImageObject(provider, into: directory)
        }
        return nil
    }

    private static func copyFileURL(_ provider: NSItemProvider, into directory: URL) async throws -> StagedFile? {
        let item = try await provider.loadItem(forTypeIdentifier: UTType.fileURL.identifier, options: nil)
        let source: URL?
        switch item {
        case let value as URL:
            source = value
        case let data as Data:
            source = URL(dataRepresentation: data, relativeTo: nil)
        default:
            source = nil
        }
        guard let source, source.isFileURL else { return nil }

        let scoped = source.startAccessingSecurityScopedResource()
        defer {
            if scoped { source.stopAccessingSecurityScopedResource() }
        }

        let destination = directory.appending(path: UUID().uuidString)
        try FileManager.default.copyItem(at: source, to: destination)
        let type = UTType(filenameExtension: source.pathExtension)
        return StagedFile(
            url: destination,
            fileName: source.lastPathComponent,
            mimeType: type?.preferredMIMEType ?? "application/octet-stream"
        )
    }

    private static func copyFileRepresentation(_ provider: NSItemProvider, typeIdentifier: String, into directory: URL) async throws -> StagedFile {
        let type = UTType(typeIdentifier)
        let suggestedName = provider.suggestedName
        return try await withCheckedThrowingContinuation { continuation in
            _ = provider.loadFileRepresentation(forTypeIdentifier: typeIdentifier) { tempURL, error in
                guard let tempURL else {
                    continuation.resume(throwing: error ?? ShareError.unreadableAttachment)
                    return
                }
                do {
                    let destination = directory.appending(path: UUID().uuidString)
                    try FileManager.default.copyItem(at: tempURL, to: destination)
                    continuation.resume(returning: StagedFile(
                        url: destination,
                        fileName: SharePayload.fileName(suggested: suggestedName, fallback: tempURL.lastPathComponent, type: type),
                        mimeType: type?.preferredMIMEType ?? "application/octet-stream"
                    ))
                } catch {
                    continuation.resume(throwing: error)
                }
            }
        }
    }

    private static func stageImageObject(_ provider: NSItemProvider, into directory: URL) async throws -> StagedFile {
        let image: UIImage = try await withCheckedThrowingContinuation { continuation in
            _ = provider.loadObject(ofClass: UIImage.self) { object, error in
                if let image = object as? UIImage {
                    continuation.resume(returning: image)
                } else {
                    continuation.resume(throwing: error ?? ShareError.unreadableAttachment)
                }
            }
        }
        guard let data = image.pngData() else { throw ShareError.unreadableAttachment }

        let destination = directory.appending(path: UUID().uuidString)
        try data.write(to: destination)
        return StagedFile(
            url: destination,
            fileName: SharePayload.fileName(suggested: provider.suggestedName, fallback: "image", type: .png),
            mimeType: "image/png"
        )
    }

    private static func fileName(suggested: String?, fallback: String, type: UTType?) -> String {
        let base = (suggested?.isEmpty == false ? suggested : nil) ?? fallback
        guard let ext = type?.preferredFilenameExtension,
              (base as NSString).pathExtension.isEmpty
        else { return base }
        return "\(base).\(ext)"
    }
}

enum ShareError: LocalizedError {
    case nothingToSave
    case unreadableAttachment
    case notConfigured

    var errorDescription: String? {
        switch self {
        case .nothingToSave:
            return "There was nothing in this share that Memory can save."
        case .unreadableAttachment:
            return "One of the shared items could not be read."
        case .notConfigured:
            return "Open the Memory app and enter the server URL and API token first."
        }
    }
}
