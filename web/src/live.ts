import { useEffect, useRef, useState } from 'react'
import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import type { Auction, AuctionChange, Filters, Me, SortKey, TimeBand, Viewer } from './types'

// The server pings every 15 seconds; longer silence means a dead connection.
const SILENCE_MS = 40_000
const RECONNECT_MIN_MS = 1000
const RECONNECT_MAX_MS = 30_000

const BANDS: TimeBand[] = ['very_short', 'short', 'medium', 'long', 'very_long']

/**
 * Applies pushed changes to a list fetched for one viewer. The list may be newer
 * than a change (a response and an event can overtake each other), so each field
 * only moves in its one possible direction: prices rise, time runs out, and an
 * ended auction stays ended and leaves the list.
 */
export function applyChanges(rows: Auction[], changes: ReadonlyMap<number, AuctionChange>, viewerName: string | null, sort: SortKey): Auction[] {
  const out = rows
    .filter((a) => (changes.get(a.id)?.status ?? 'active') === 'active')
    .map((a) => {
      const c = changes.get(a.id)
      if (!c) return a
      const next = { ...a }
      if (BANDS.indexOf(c.time_band) < BANDS.indexOf(a.time_band)) next.time_band = c.time_band
      // The first bid may equal the start price.
      if (c.current_price > a.current_price || (c.top_bidder_name !== null && !a.has_bids)) {
        next.current_price = c.current_price
        next.min_next_bid = c.min_next_bid
        next.top_bidder_name = c.top_bidder_name
        next.has_bids = true
        next.is_mine = c.top_bidder_name === viewerName // names are unique
        next.i_have_bid = a.i_have_bid || next.is_mine
      }
      return next
    })
  // Other orders do not depend on anything that changes. Sorting is stable, so
  // equal prices keep the server's order.
  if (sort === 'price_asc') out.sort((a, b) => a.current_price - b.current_price)
  if (sort === 'price_desc') out.sort((a, b) => b.current_price - a.current_price)
  return out
}

/** Delay before reconnect attempt n (0, 1, ...), spread out so that clients do not all return at once. */
export function reconnectDelay(attempt: number, random = Math.random()): number {
  return Math.min(RECONNECT_MAX_MS, RECONNECT_MIN_MS * 2 ** attempt) * (0.5 + random / 2)
}

export function eventsPath(viewer: Viewer | null): string {
  return viewer?.impersonated ? `/api/events?dev_user_id=${viewer.id}` : '/api/events'
}

// The latest change of each auction since the stream was opened, so that a list
// response that was already on its way cannot bring back an older price.
const latest = new Map<number, AuctionChange>()

export function withLatest(rows: Auction[], viewerName: string | null, sort: SortKey): Auction[] {
  return applyChanges(rows, latest, viewerName, sort)
}

function receive(queryClient: QueryClient, viewer: Viewer | null, viewerName: string | null, name: string, data: unknown) {
  switch (name) {
    case 'ready': {
      // Whatever happened before the stream opened has to be loaded.
      void queryClient.invalidateQueries({ queryKey: ['auctions'] })
      void queryClient.invalidateQueries({ queryKey: ['inbox'] })
      void queryClient.invalidateQueries({ queryKey: ['roster'] })
      const { player_id } = data as { player_id: number | null }
      if (player_id !== (viewer?.id ?? null)) void queryClient.invalidateQueries({ queryKey: ['session'] })
      return
    }
    case 'auctions': {
      const { auctions, added } = data as { auctions: AuctionChange[]; added: boolean }
      for (const c of auctions) latest.set(c.id, c)
      const changes = new Map(auctions.map((c) => [c.id, c]))
      for (const query of queryClient.getQueryCache().findAll({ queryKey: ['auctions'] })) {
        const filters = query.queryKey[2] as Filters
        queryClient.setQueryData<Auction[]>(query.queryKey, (rows) => rows && applyChanges(rows, changes, viewerName, filters.sort))
      }
      // Everyone hears of a new round at the same moment: spread the requests.
      if (added) setTimeout(() => void queryClient.invalidateQueries({ queryKey: ['auctions'] }), Math.random() * 2000)
      return
    }
    case 'me': {
      const me = data as Me
      const key = ['me', viewer]
      // A response still on its way may be older than this event.
      void queryClient.cancelQueries({ queryKey: key }).then(() => {
        const before = queryClient.getQueryData<Me>(key)
        queryClient.setQueryData(key, me)
        if (before && before.inbox_count !== me.inbox_count) {
          void queryClient.invalidateQueries({ queryKey: ['inbox', viewer] })
          void queryClient.invalidateQueries({ queryKey: ['roster', viewer] })
          void queryClient.invalidateQueries({ queryKey: ['dungeon', viewer] })
        }
      })
      return
    }
    case 'session_ended':
      void queryClient.invalidateQueries({ queryKey: ['session'] })
  }
}

/**
 * Keeps the query cache up to date from the server's event stream while the page
 * is visible. Returns whether the stream is up; the caller polls while it is not.
 * onChanges gets every pushed auction change, whatever the list currently shows.
 */
export function useLiveUpdates(
  enabled: boolean,
  viewer: Viewer | null,
  viewerName: string | null,
  onChanges: (changes: AuctionChange[]) => void,
): boolean {
  const queryClient = useQueryClient()
  // Kept in a ref so that a new callback does not reopen the stream.
  const onChangesRef = useRef(onChanges)
  useEffect(() => {
    onChangesRef.current = onChanges
  }, [onChanges])
  const [live, setLive] = useState(false)
  const path = eventsPath(viewer)
  const viewerId = viewer?.id

  useEffect(() => {
    if (!enabled) return
    let source: EventSource | null = null
    let timer: ReturnType<typeof setTimeout> | undefined // reconnect, or silence while connected
    let attempt = 0

    const close = () => {
      clearTimeout(timer)
      source?.close()
      source = null
      setLive(false)
    }
    // EventSource's own reconnecting gives up on an error status and does not back off.
    const retry = () => {
      close()
      timer = setTimeout(open, reconnectDelay(attempt++))
    }
    const open = () => {
      close()
      latest.clear()
      source = new EventSource(path)
      timer = setTimeout(retry, SILENCE_MS)
      source.onerror = retry
      for (const name of ['ready', 'auctions', 'me', 'session_ended', 'ping']) {
        source.addEventListener(name, (e) => {
          clearTimeout(timer)
          timer = setTimeout(retry, SILENCE_MS)
          if (name === 'ready') {
            attempt = 0
            setLive(true)
          }
          const data: unknown = JSON.parse((e as MessageEvent<string>).data)
          receive(queryClient, viewer, viewerName, name, data)
          if (name === 'auctions') onChangesRef.current((data as { auctions: AuctionChange[] }).auctions)
        })
      }
    }
    // Browsers allow only six HTTP/1.1 connections per site, shared by all tabs,
    // so a hidden tab must not keep one.
    const onVisibility = () => (document.hidden ? close() : open())

    onVisibility()
    document.addEventListener('visibilitychange', onVisibility)
    // Do not sit out the reconnect delay when the network is back.
    window.addEventListener('online', onVisibility)
    return () => {
      document.removeEventListener('visibilitychange', onVisibility)
      window.removeEventListener('online', onVisibility)
      close()
    }
    // path and viewerId identify the viewer; the object itself changes on every render.
  }, [enabled, path, viewerId, viewerName, queryClient])

  return live
}
