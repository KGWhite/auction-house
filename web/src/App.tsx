import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, api } from './api'
import { AuctionTable } from './components/AuctionTable'
import { AuthPanel } from './components/AuthPanel'
import { FilterBar } from './components/FilterBar'
import { InboxPanel } from './components/InboxPanel'
import { StatusBar } from './components/StatusBar'
import { secondsAgo } from './format'
import type { Filters, Session, User, Viewer } from './types'

const POLL_MS = 2000

function useNow(intervalMs: number): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), intervalMs)
    return () => clearInterval(id)
  }, [intervalMs])
  return now
}

export default function App() {
  const queryClient = useQueryClient()
  const [impersonatedId, setImpersonatedId] = useState<number | null>(null)
  const [filters, setFilters] = useState<Filters>({ bracket: 'all', type: '', sort: 'ending' })

  const sessionQuery = useQuery({
    queryKey: ['session'],
    queryFn: api.session,
    staleTime: Infinity,
    // Nothing works without it, so keep trying when the server is unreachable.
    refetchInterval: (q) => (q.state.status === 'error' ? POLL_MS : false),
  })
  const player = sessionQuery.data?.player ?? null
  const devMode = sessionQuery.data?.dev_mode ?? false
  const usersQuery = useQuery({ queryKey: ['users'], queryFn: api.users, staleTime: Infinity, enabled: devMode })
  const users = usersQuery.data ?? []

  const viewer: Viewer | null =
    impersonatedId !== null ? { id: impersonatedId, impersonated: true } : player ? { id: player.id, impersonated: false } : null

  // The bracket filter defaults to the acting player's own bracket.
  const ownBracket = (impersonatedId !== null ? users.find((u) => u.id === impersonatedId) : player)?.level_bracket
  useEffect(() => {
    setFilters((f) => ({ ...f, bracket: ownBracket ?? 'all' }))
  }, [viewer?.id, ownBracket])

  const setPlayer = (p: User | null) => {
    queryClient.setQueryData<Session>(['session'], { player: p, dev_mode: devMode })
  }
  const logout = useMutation({ mutationFn: api.logout, onSuccess: () => setPlayer(null) })

  const meQuery = useQuery({
    queryKey: ['me', viewer],
    queryFn: () => api.me(viewer!),
    enabled: viewer !== null,
    refetchInterval: POLL_MS,
  })

  const auctionsQuery = useQuery({
    queryKey: ['auctions', viewer, filters],
    queryFn: () => api.auctions(viewer, filters),
    enabled: sessionQuery.isSuccess,
    refetchInterval: POLL_MS,
    placeholderData: keepPreviousData,
  })

  const inboxQuery = useQuery({
    queryKey: ['inbox', viewer],
    queryFn: () => api.inbox(viewer!),
    enabled: viewer !== null,
    refetchInterval: POLL_MS,
  })

  // The session ended (expired, or logged out in another tab): ask who we are,
  // which brings back the login form.
  const sessionEnded = meQuery.error instanceof ApiError && meQuery.error.status === 401
  useEffect(() => {
    if (sessionEnded) void queryClient.invalidateQueries({ queryKey: ['session'] })
  }, [sessionEnded, queryClient])

  const now = useNow(1000)
  const updatedAgo = auctionsQuery.dataUpdatedAt > 0 ? secondsAgo(auctionsQuery.dataUpdatedAt, now) : null
  const failed = sessionQuery.isError || (meQuery.isError && !sessionEnded) || auctionsQuery.isError || logout.isError

  return (
    <div className="min-h-screen">
      <StatusBar
        player={player}
        viewer={viewer}
        me={viewer ? meQuery.data : undefined}
        devMode={devMode}
        users={users}
        impersonatedId={impersonatedId}
        loggingOut={logout.isPending}
        onImpersonate={setImpersonatedId}
        onLogout={() => logout.mutate()}
      />
      <main className="mx-auto max-w-6xl space-y-4 px-4 py-4">
        {failed && (
          <div role="alert" className="rounded-lg bg-red-50 px-4 py-3 text-sm text-red-700 ring-1 ring-red-200">
            無法連線到伺服器，請稍後再試。
          </div>
        )}
        {sessionQuery.isSuccess && viewer === null && <AuthPanel onLoggedIn={setPlayer} />}
        <FilterBar filters={filters} secondsSinceUpdate={updatedAgo} onChange={setFilters} />
        <AuctionTable auctions={auctionsQuery.data ?? []} me={meQuery.data} viewer={viewer} />
        {viewer && <InboxPanel items={inboxQuery.data ?? []} />}
      </main>
    </div>
  )
}
