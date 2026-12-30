export type CaptureSource = 'ios_share' | 'ios_app' | 'web' | 'api'

export type ExtractionStatus = 'pending' | 'succeeded' | 'empty' | 'failed' | 'unsupported'

export type CaptureFile = {
  id: string
  position: number
  sha256: string
  file_name: string
  media_type: string
  size_bytes: number
  extraction_status: ExtractionStatus
  extractor: string | null
}

export type Capture = {
  id: string
  source: CaptureSource
  text: string | null
  url: string | null
  captured_at: string
  received_at: string
  files: CaptureFile[]
}

export type CapturePage = {
  items: Capture[]
  next_before: string | null
}

export type SearchHit = {
  capture: Capture
  rank: number
  matched_file: string | null
  snippet: string
}

export const SNIPPET_START = String.fromCharCode(0xe000)
export const SNIPPET_STOP = String.fromCharCode(0xe001)

const TOKEN_KEY = 'pm.apiToken'

export const getToken = () => localStorage.getItem(TOKEN_KEY)
export const setToken = (token: string) => localStorage.setItem(TOKEN_KEY, token)
export const clearToken = () => localStorage.removeItem(TOKEN_KEY)

export class UnauthorizedError extends Error {}

async function request(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers)
  headers.set('Authorization', `Bearer ${getToken() ?? ''}`)

  const res = await fetch(path, { ...init, headers })
  if (res.status === 401) {
    throw new UnauthorizedError('The API token was rejected')
  }
  if (!res.ok) {
    const body = await res.json().catch(() => null)
    throw new Error(body?.error ?? `Request failed with status ${res.status}`)
  }
  return res
}

export async function listCaptures(before?: string): Promise<CapturePage> {
  const params = new URLSearchParams({ limit: '20' })
  if (before) params.set('before', before)
  const res = await request(`/api/captures?${params}`)
  return res.json()
}

export async function createCapture(form: FormData, idempotencyKey: string): Promise<Capture> {
  const res = await request('/api/captures', {
    method: 'POST',
    body: form,
    headers: { 'Idempotency-Key': idempotencyKey },
  })
  return res.json()
}

export async function searchCaptures(query: string): Promise<SearchHit[]> {
  const res = await request(`/api/search?${new URLSearchParams({ q: query })}`)
  const body: { items: SearchHit[] } = await res.json()
  return body.items
}

export async function fetchFile(fileId: string): Promise<Blob> {
  const res = await request(`/api/files/${fileId}/content`)
  return res.blob()
}
