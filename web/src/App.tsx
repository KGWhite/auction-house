import { useEffect, useLayoutEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, api } from './api'
import { AuctionTable } from './components/AuctionTable'
import { AuthPage } from './components/AuthPage'
import { AuthPanel } from './components/AuthPanel'
import { BackBar } from './components/BackBar'
import { DevPicker } from './components/DevPicker'
import { DungeonPanel } from './components/DungeonPanel'
import { FilterBar } from './components/FilterBar'
import { InboxPanel } from './components/InboxPanel'
import { Nav } from './components/Nav'
import { NewVersion } from './components/NewVersion'
import { Notices } from './components/Notices'
import { SlavesPanel } from './components/SlavesPanel'
import { StatusBar } from './components/StatusBar'
import { secondsAgo } from './format'
import { useLiveUpdates, withLatest } from './live'
import { useNotices } from './notices'
import { useNewVersion, useOnline } from './pwa'
import { authModeFromPath, navigate, openFrom, redirectFor, showView, usePath, useView } from './view'
import type { Filters, Session, User, Viewer } from './types'

// Only while the event stream is down.
const POLL_MS = 5000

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
  const [slaveId, setSlaveId] = useState<number | null>(null)

  const sessionQuery = useQuery({
    queryKey: ['session'],
    queryFn: api.session,
    staleTime: Infinity,
    // Nothing works without it, so keep trying when the server is unreachable.
    refetchInterval: (q) => (q.state.status === 'error' ? POLL_MS : false),
    // The login page has no event stream to tell that another tab logged in.
    refetchOnWindowFocus: (q) => (q.state.data?.player === null ? 'always' : false),
  })
  const player = sessionQuery.data?.player ?? null
  const devMode = sessionQuery.data?.dev_mode ?? false
  const usersQuery = useQuery({ queryKey: ['users'], queryFn: api.users, staleTime: Infinity, enabled: devMode })
  const users = usersQuery.data ?? []

  const viewer: Viewer | null =
    impersonatedId !== null ? { id: impersonatedId, impersonated: true } : player ? { id: player.id, impersonated: false } : null

  // The bracket filter starts at the acting player's own bracket. It stays there
  // after a level-up: the player may still be bidding in the old one.
  const actor = impersonatedId !== null ? users.find((u) => u.id === impersonatedId) : player
  const ownBracket = actor?.level_bracket
  const viewerName = actor?.name ?? null
  useEffect(() => {
    setFilters((f) => ({ ...f, bracket: ownBracket ?? 'all' }))
  }, [viewer?.id])

  const setPlayer = (p: User | null) => {
    queryClient.setQueryData<Session>(['session'], { player: p, dev_mode: devMode })
  }
  const logout = useMutation({ mutationFn: api.logout, onSuccess: () => setPlayer(null) })

  // The address follows the session: the login page without a player, else the game.
  const path = usePath()
  const view = useView()
  const loggedOut = sessionQuery.data !== undefined && viewer === null
  const loggedOutHere = !logout.isIdle
  const [hasPlayed, setHasPlayed] = useState(false)
  useLayoutEffect(() => {
    if (viewer !== null) setHasPlayed(true)
    else if (!loggedOut) return // not known yet
    // Whoever logs in after a logout starts at the auctions.
    const url = redirectFor(viewer !== null, path, loggedOut && loggedOutHere ? '' : window.location.hash)
    if (url) navigate(url, 'replace')
  }, [viewer !== null, loggedOut, loggedOutHere, path])

  const live = useLiveUpdates(viewer !== null, viewer, viewerName, (changes) => onChanges(changes))
  const online = useOnline()
  const newVersion = useNewVersion(live)
  const refetchInterval = live ? false : POLL_MS

  const meQuery = useQuery({
    queryKey: ['me', viewer],
    queryFn: () => api.me(viewer!),
    enabled: viewer !== null,
    refetchInterval,
  })

  const auctionsQuery = useQuery({
    queryKey: ['auctions', viewer, filters],
    queryFn: async () => withLatest(await api.auctions(viewer, filters), viewerName, filters.sort),
    enabled: viewer !== null,
    refetchInterval,
    placeholderData: keepPreviousData,
  })

  const inboxQuery = useQuery({
    queryKey: ['inbox', viewer],
    queryFn: () => api.inbox(viewer!),
    enabled: viewer !== null,
    refetchInterval,
  })

  const rosterQuery = useQuery({
    queryKey: ['roster', viewer],
    queryFn: () => api.roster(viewer!),
    enabled: viewer !== null && view !== 'dungeon',
    refetchInterval,
  })
  const dungeonQuery = useQuery({
    queryKey: ['dungeon', viewer],
    queryFn: () => api.dungeon(viewer!),
    enabled: viewer !== null && (view === 'dungeon' || view === 'slaves'), // the slaves' page shows who is in the team
  })
  const showSlave = (id: number) => {
    setSlaveId(id)
    showView('slaves')
  }
  const adjustSlave = (id: number) => {
    setSlaveId(id)
    openFrom('dungeon', 'slaves')
  }
  const showAuctions = (type: string) => {
    setFilters((f) => ({ ...f, type }))
    showView('auctions')
  }

  // Placeholder rows may still be another player's.
  const ownRows = auctionsQuery.isPlaceholderData ? undefined : auctionsQuery.data
  const { notices, onChanges, onSold, dismiss } = useNotices(viewer?.id, viewerName, ownRows, inboxQuery.data, meQuery.data)

  // The session ended (expired, or logged out in another tab): ask who we are,
  // which leads to the login page.
  const sessionEnded = meQuery.error instanceof ApiError && meQuery.error.status === 401
  useEffect(() => {
    if (sessionEnded) void queryClient.invalidateQueries({ queryKey: ['session'] })
  }, [sessionEnded, queryClient])

  const now = useNow(1000)
  // Nothing is fetched while waiting for the supply, so count down here.
  const me = meQuery.data && {
    ...meQuery.data,
    supply: {
      ...meQuery.data.supply,
      wait_seconds: Math.max(0, meQuery.data.supply.wait_seconds - secondsAgo(meQuery.dataUpdatedAt, now)),
    },
  }
  const updatedAgo = auctionsQuery.dataUpdatedAt > 0 ? secondsAgo(auctionsQuery.dataUpdatedAt, now) : null
  const failed = sessionQuery.isError || (meQuery.isError && !sessionEnded) || auctionsQuery.isError || logout.isError

  const alerts = (
    <>
      {!online && (
        <div role="alert" className="slab border-l-4 border-pompeii px-4 py-6 text-center">
          <p className="text-xl font-bold text-pompeii">沒有網路連線</p>
          <p className="mt-2 text-sm text-balance">拍賣價格隨時在變，所以先不顯示。恢復連線後會自動更新。</p>
        </div>
      )}
      {online && failed && (
        <div role="alert" className="slab border-l-4 border-pompeii px-4 py-3 text-sm font-medium text-pompeii">
          無法連線到伺服器，請稍後再試。
        </div>
      )}
    </>
  )

  // Also while it is not known yet whether somebody is logged in; then without the form.
  if (viewer === null) {
    return (
      <AuthPage>
        {alerts}
        {loggedOut && (
          <div className={online ? 'space-y-4' : 'hidden'}>
            <AuthPanel
              mode={authModeFromPath(path) ?? 'login'}
              sessionEnded={hasPlayed && !loggedOutHere}
              onLoggedIn={(p) => {
                logout.reset()
                setPlayer(p)
              }}
            />
            {devMode && (
              <div className="on-dark flex justify-center rounded-sm bg-wine p-3">
                <DevPicker users={users} impersonatedId={impersonatedId} onImpersonate={setImpersonatedId} />
              </div>
            )}
          </div>
        )}
      </AuthPage>
    )
  }

  return (
    <div className="min-h-screen">
      <StatusBar
        player={player}
        viewer={viewer}
        me={online ? me : undefined}
        devMode={devMode}
        users={users}
        impersonatedId={impersonatedId}
        loggingOut={logout.isPending}
        onImpersonate={setImpersonatedId}
        onLogout={() => logout.mutate()}
      />
      <Nav view={view} inboxCount={online ? meQuery.data?.inbox_count : undefined} />
      <main className="relative mx-auto max-w-6xl space-y-5 px-3 pt-5 pb-10 sm:px-4">
        {alerts}
        {/* Hidden rather than removed, so that a half typed bid survives. */}
        <div className={online ? 'space-y-5' : 'hidden'}>
          {/* Kept while another view is open, so that a half typed bid survives. */}
          <div className={view === 'auctions' ? 'space-y-5' : 'hidden'}>
            <FilterBar filters={filters} ownBracket={meQuery.data?.level_bracket} live={live} secondsSinceUpdate={updatedAgo} onChange={setFilters} />
            <AuctionTable auctions={auctionsQuery.data ?? []} me={meQuery.data} viewer={viewer} roster={rosterQuery.data} slaveId={slaveId} onSelectSlave={setSlaveId} />
          </div>
          {view === 'slaves' && <BackBar />}
          {view === 'slaves' && (
            <SlavesPanel
              key={`${viewer.id}:${viewer.impersonated}`}
              viewer={viewer}
              roster={rosterQuery.data}
              dungeon={dungeonQuery.data}
              failed={rosterQuery.isError}
              selectedId={slaveId}
              onSelect={setSlaveId}
              onShowAuctions={showAuctions}
              onSold={onSold}
            />
          )}
          {view === 'dungeon' && (
            <DungeonPanel
              key={`${viewer.id}:${viewer.impersonated}`}
              viewer={viewer}
              dungeon={dungeonQuery.data}
              secondsSinceUpdate={secondsAgo(dungeonQuery.dataUpdatedAt, now)}
              failed={dungeonQuery.isError}
              onShowSlave={adjustSlave}
              onShowAuctions={showAuctions}
            />
          )}
          {view === 'inbox' && <InboxPanel key={`${viewer.id}:${viewer.impersonated}`} viewer={viewer} items={inboxQuery.data ?? []} roster={rosterQuery.data} onShowSlave={showSlave} onSold={onSold} />}
        </div>
      </main>
      <Notices
        notices={notices}
        onDismiss={dismiss}
        onShowBracket={(bracket) => {
          setFilters((f) => ({ ...f, bracket }))
          showView('auctions')
        }}
        onShowSlave={showSlave}
      >
        {newVersion.available && <NewVersion onDismiss={newVersion.dismiss} />}
      </Notices>
    </div>
  )
}
