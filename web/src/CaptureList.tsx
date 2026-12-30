import { useEffect, useState } from 'react'
import {
  fetchFile,
  SNIPPET_START,
  SNIPPET_STOP,
  type Capture,
  type CaptureFile,
  type CaptureSource,
  type ExtractionStatus,
  type SearchHit,
} from './api'

const previewableImages = new Set(['image/jpeg', 'image/png', 'image/gif', 'image/webp'])
const browserViewable = new Set([...previewableImages, 'application/pdf', 'text/plain'])

const sourceLabels: Record<CaptureSource, string> = {
  ios_share: 'iPhone share',
  ios_app: 'iPhone app',
  web: 'Web',
  api: 'API',
}

const extractionLabels: Record<ExtractionStatus, string> = {
  pending: 'reading text…',
  succeeded: 'text searchable',
  empty: 'no text found (scanned? needs OCR)',
  failed: 'text extraction failed',
  unsupported: 'no text extraction yet',
}

type ErrorHandler = (err: unknown) => void

export function CaptureList({ items, onError }: { items: Capture[]; onError: ErrorHandler }) {
  return (
    <ul className="captures">
      {items.map((c) => (
        <CaptureCard key={c.id} capture={c} onError={onError} />
      ))}
    </ul>
  )
}

export function SearchResults({ hits, onError }: { hits: SearchHit[]; onError: ErrorHandler }) {
  return (
    <ul className="captures">
      {hits.map((h) => (
        <CaptureCard key={h.capture.id} capture={h.capture} hit={h} onError={onError} />
      ))}
    </ul>
  )
}

function CaptureCard({ capture: c, hit, onError }: { capture: Capture; hit?: SearchHit; onError: ErrorHandler }) {
  return (
    <li className="card">
      <div className="meta">
        <span className="badge">{sourceLabels[c.source]}</span>
        <time dateTime={c.received_at} title={`Captured ${formatDate(c.captured_at)}`}>
          {formatDate(c.received_at)}
        </time>
      </div>
      {hit && (
        <p className="snippet">
          <span className="muted">{hit.matched_file ? `Found in ${hit.matched_file}: ` : 'Found: '}</span>
          <Highlighted text={hit.snippet} />
        </p>
      )}
      {c.text && <p className="text">{c.text}</p>}
      {c.url && (
        <a className="url" href={c.url} target="_blank" rel="noopener noreferrer">
          {c.url}
        </a>
      )}
      {c.files.length > 0 && (
        <ul className="files">
          {c.files.map((f) => (
            <FileItem key={f.id} file={f} onError={onError} />
          ))}
        </ul>
      )}
    </li>
  )
}

function Highlighted({ text }: { text: string }) {
  const parts = text.split(SNIPPET_START)
  return (
    <>
      {parts.map((part, i) => {
        if (i === 0) return <span key={i}>{part}</span>
        const [marked, rest = ''] = part.split(SNIPPET_STOP)
        return (
          <span key={i}>
            <mark>{marked}</mark>
            {rest}
          </span>
        )
      })}
    </>
  )
}

function FileItem({ file, onError }: { file: CaptureFile; onError: (err: unknown) => void }) {
  const [preview, setPreview] = useState<string | null>(null)

  useEffect(() => {
    if (!previewableImages.has(file.media_type)) return
    let objectUrl: string | null = null
    let cancelled = false
    fetchFile(file.id)
      .then((blob) => {
        if (cancelled) return
        objectUrl = URL.createObjectURL(blob)
        setPreview(objectUrl)
      })
      .catch(onError)
    return () => {
      cancelled = true
      if (objectUrl) URL.revokeObjectURL(objectUrl)
    }
  }, [file.id, file.media_type, onError])

  async function withBlobUrl(action: (url: string) => void) {
    try {
      const url = URL.createObjectURL(await fetchFile(file.id))
      action(url)
      setTimeout(() => URL.revokeObjectURL(url), 60_000)
    } catch (err) {
      onError(err)
    }
  }

  function open() {
    withBlobUrl((url) => window.open(url, '_blank', 'noopener'))
  }

  function download() {
    withBlobUrl((url) => {
      const a = document.createElement('a')
      a.href = url
      a.download = file.file_name
      a.click()
    })
  }

  return (
    <li className="file">
      {preview && <img src={preview} alt={file.file_name} />}
      <div className="file-info">
        <span className="file-name">{file.file_name}</span>
        <span className="muted">
          {file.media_type} · {formatBytes(file.size_bytes)} · {extractionLabel(file)}
        </span>
      </div>
      <div className="file-actions">
        {browserViewable.has(file.media_type) && (
          <button type="button" className="link" onClick={open}>
            Open
          </button>
        )}
        <button type="button" className="link" onClick={download}>
          Download
        </button>
      </div>
    </li>
  )
}

function extractionLabel(file: CaptureFile) {
  if (file.extraction_status === 'succeeded' && file.extractor === 'tesseract_ocr') return 'text read by OCR'
  return extractionLabels[file.extraction_status]
}

function formatDate(iso: string) {
  return new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

function formatBytes(n: number) {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}
