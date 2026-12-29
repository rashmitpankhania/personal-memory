import { useRef, useState, type FormEvent } from 'react'
import { createCapture, type Capture } from './api'

type Props = {
  onCreated: (capture: Capture) => void
  onError: (err: unknown) => void
}

export function CaptureForm({ onCreated, onError }: Props) {
  const [text, setText] = useState('')
  const [url, setUrl] = useState('')
  const [files, setFiles] = useState<File[]>([])
  const [submitting, setSubmitting] = useState(false)
  const idempotencyKey = useRef(crypto.randomUUID())
  const fileInput = useRef<HTMLInputElement>(null)

  const empty = !text.trim() && !url.trim() && files.length === 0

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (empty) return

    const form = new FormData()
    form.set('source', 'web')
    form.set('captured_at', new Date().toISOString())
    if (text.trim()) form.set('text', text)
    if (url.trim()) form.set('url', url.trim())
    for (const f of files) form.append('file', f, f.name)

    setSubmitting(true)
    try {
      onCreated(await createCapture(form, idempotencyKey.current))
      setText('')
      setUrl('')
      setFiles([])
      if (fileInput.current) fileInput.current.value = ''
      idempotencyKey.current = crypto.randomUUID()
    } catch (err) {
      onError(err)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <form onSubmit={submit} className="card capture-form">
      <textarea
        aria-label="Text"
        placeholder="Something to remember…"
        rows={3}
        value={text}
        onChange={(e) => setText(e.target.value)}
      />
      <input
        aria-label="URL"
        type="url"
        placeholder="https://…"
        value={url}
        onChange={(e) => setUrl(e.target.value)}
      />
      <div className="row">
        <input
          ref={fileInput}
          aria-label="Files"
          type="file"
          multiple
          onChange={(e) => setFiles(Array.from(e.target.files ?? []))}
        />
        <button type="submit" disabled={submitting || empty}>
          {submitting ? 'Saving…' : 'Save'}
        </button>
      </div>
    </form>
  )
}
