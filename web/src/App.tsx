import { useCallback, useEffect, useState, type FormEvent } from 'react'
import {
  clearToken,
  getToken,
  listCaptures,
  searchCaptures,
  setToken,
  UnauthorizedError,
  type Capture,
  type SearchHit,
} from './api'
import { CaptureForm } from './CaptureForm'
import { CaptureList, SearchResults } from './CaptureList'

type Search = { query: string; hits: SearchHit[] }

export default function App() {
  const [token, setTokenState] = useState(getToken())
  const [items, setItems] = useState<Capture[]>([])
  const [nextBefore, setNextBefore] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [search, setSearch] = useState<Search | null>(null)

  const signOut = useCallback(() => {
    clearToken()
    setTokenState(null)
    setItems([])
    setNextBefore(null)
    setSearch(null)
  }, [])

  const handleError = useCallback(
    (err: unknown) => {
      if (err instanceof UnauthorizedError) {
        signOut()
        return
      }
      setError(err instanceof Error ? err.message : String(err))
    },
    [signOut],
  )

  const load = useCallback(
    async (before?: string) => {
      setLoading(true)
      setError(null)
      try {
        const page = await listCaptures(before)
        setItems((prev) => (before ? [...prev, ...page.items] : page.items))
        setNextBefore(page.next_before)
      } catch (err) {
        handleError(err)
      } finally {
        setLoading(false)
      }
    },
    [handleError],
  )

  const runSearch = useCallback(
    async (query: string) => {
      setLoading(true)
      setError(null)
      try {
        setSearch({ query, hits: await searchCaptures(query) })
      } catch (err) {
        handleError(err)
      } finally {
        setLoading(false)
      }
    },
    [handleError],
  )

  useEffect(() => {
    if (token) load()
  }, [token, load])

  if (!token) {
    return (
      <TokenForm
        onSave={(t) => {
          setToken(t)
          setTokenState(t)
        }}
      />
    )
  }

  return (
    <main>
      <header>
        <h1>Personal Memory</h1>
        <button type="button" className="link" onClick={signOut}>
          Sign out
        </button>
      </header>

      <CaptureForm
        onCreated={(c) => setItems((prev) => [c, ...prev.filter((p) => p.id !== c.id)])}
        onError={handleError}
      />

      <SearchBar
        onSearch={runSearch}
        onClear={() => {
          setSearch(null)
          load()
        }}
        active={search !== null}
      />

      {error && <p className="error">{error}</p>}

      {search ? (
        <>
          <p className="muted">
            {search.hits.length === 0
              ? `Nothing found for “${search.query}”.`
              : `${search.hits.length} result${search.hits.length === 1 ? '' : 's'} for “${search.query}”`}
          </p>
          <SearchResults hits={search.hits} onError={handleError} />
        </>
      ) : (
        <>
          <CaptureList items={items} onError={handleError} />
          {items.length === 0 && !loading && <p className="muted">Nothing captured yet.</p>}
          {nextBefore && (
            <button type="button" disabled={loading} onClick={() => load(nextBefore)}>
              {loading ? 'Loading…' : 'Load more'}
            </button>
          )}
        </>
      )}
    </main>
  )
}

function SearchBar({
  onSearch,
  onClear,
  active,
}: {
  onSearch: (query: string) => void
  onClear: () => void
  active: boolean
}) {
  const [value, setValue] = useState('')

  function submit(e: FormEvent) {
    e.preventDefault()
    if (value.trim()) onSearch(value.trim())
  }

  return (
    <form onSubmit={submit} className="search row">
      <input
        type="search"
        aria-label="Search"
        placeholder="Search captures and file contents…"
        value={value}
        onChange={(e) => setValue(e.target.value)}
      />
      <button type="submit" disabled={!value.trim()}>
        Search
      </button>
      {active && (
        <button
          type="button"
          className="link"
          onClick={() => {
            setValue('')
            onClear()
          }}
        >
          Clear
        </button>
      )}
    </form>
  )
}

function TokenForm({ onSave }: { onSave: (token: string) => void }) {
  const [value, setValue] = useState('')

  function submit(e: FormEvent) {
    e.preventDefault()
    if (value.trim()) onSave(value.trim())
  }

  return (
    <main className="narrow">
      <h1>Personal Memory</h1>
      <form onSubmit={submit} className="card">
        <label htmlFor="token">API token</label>
        <input
          id="token"
          type="password"
          autoComplete="off"
          value={value}
          onChange={(e) => setValue(e.target.value)}
          placeholder="Value of PM_API_TOKEN"
        />
        <button type="submit">Continue</button>
      </form>
    </main>
  )
}
