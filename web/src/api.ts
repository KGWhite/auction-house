import type { Auction, BidResponse, Dungeon, FightResult, Filters, InboxItem, Me, Roster, Session, User, Viewer } from './types'

export class ApiError extends Error {
  status: number
  code: string
  minNextBid?: number

  constructor(status: number, code: string, message: string, minNextBid?: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.minNextBid = minNextBid
  }
}

interface RequestOptions {
  method?: string
  viewer?: Viewer | null
  body?: unknown
  idempotencyKey?: string
  /** Let the browser finish sending it when the page is closed or reloaded. */
  keepalive?: boolean
}

async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  // A logged in player is identified by the session cookie, which the browser adds.
  if (opts.viewer?.impersonated) headers['X-Dev-User-Id'] = String(opts.viewer.id)
  if (opts.idempotencyKey) headers['Idempotency-Key'] = opts.idempotencyKey
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json'

  let res: Response
  let text: string
  try {
    res = await fetch(path, {
      method: opts.method ?? 'GET',
      headers,
      keepalive: opts.keepalive,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
    })
    text = await res.text()
  } catch {
    throw new ApiError(0, 'network_error', 'network error')
  }

  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }
  if (!res.ok) {
    const err = (data as { error?: { code?: string; message?: string; min_next_bid?: number } } | null)?.error
    throw new ApiError(res.status, err?.code ?? 'unknown_error', err?.message ?? res.statusText, err?.min_next_bid)
  }
  return data as T
}

/** RFC 4122 v4 UUID; falls back when crypto.randomUUID is unavailable (non-secure contexts). */
export function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  const b = crypto.getRandomValues(new Uint8Array(16))
  b[6] = (b[6] & 0x0f) | 0x40
  b[8] = (b[8] & 0x3f) | 0x80
  const h = Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('')
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`
}

export function auctionsPath(f: Filters): string {
  const p = new URLSearchParams()
  if (f.bracket !== 'all') p.set('bracket', String(f.bracket))
  if (f.type) p.set('type', f.type)
  p.set('sort', f.sort)
  return `/api/auctions?${p.toString()}`
}

/** True when a failed request may still have been carried out by the server. */
export function isOutcomeUnknown(err: unknown): boolean {
  return !(err instanceof ApiError) || err.status < 400 || err.status >= 500
}

// Keys of requests without a definitive answer yet. Module state, so a retry
// still finds its key after the component that sent it was unmounted (e.g. by
// changing a filter).
const unresolvedKeys = new Map<string, string>()

/**
 * Repeating an action whose outcome is unknown (timeout, 5xx) reuses its
 * Idempotency-Key, so the server replays the original result if it did go
 * through. Once the server has accepted or rejected it, the next call is a new action.
 */
async function once<T>(action: string, send: (idempotencyKey: string) => Promise<T>): Promise<T> {
  const key = unresolvedKeys.get(action) ?? newIdempotencyKey()
  unresolvedKeys.set(action, key)
  try {
    const res = await send(key)
    unresolvedKeys.delete(action)
    return res
  } catch (err) {
    if (!isOutcomeUnknown(err)) unresolvedKeys.delete(action)
    throw err
  }
}

export const api = {
  session: () => request<Session>('/api/session'),
  login: (name: string, password: string) =>
    request<{ player: User }>('/api/login', { method: 'POST', body: { name, password } }),
  register: (name: string, password: string) =>
    request<{ player: User }>('/api/register', { method: 'POST', body: { name, password } }),
  logout: () => request<null>('/api/logout', { method: 'POST' }),
  changePassword: (current: string, next: string) =>
    request<null>('/api/me/password', { method: 'POST', body: { current_password: current, new_password: next } }),
  users: () => request<{ users: User[] }>('/api/users').then((r) => r.users),
  me: (viewer: Viewer) => request<Me>('/api/me', { viewer }),
  claimSupply: (viewer: Viewer) => request<{ amount: number }>('/api/me/supply', { method: 'POST', viewer }),
  inbox: (viewer: Viewer) => request<{ items: InboxItem[] }>('/api/me/inbox', { viewer }).then((r) => r.items),
  roster: (viewer: Viewer) => request<Roster>('/api/me/roster', { viewer }),
  /** Puts an item on a slave, or takes it off with null. Returns everything as it is afterwards; safe to repeat. */
  wear: (viewer: Viewer, itemId: number, slaveId: number | null) =>
    request<Roster>(`/api/me/equipment/${itemId}`, { method: 'PUT', viewer, body: { slave_id: slaveId }, keepalive: true }),
  /** Takes everything off a slave; answers like wear. */
  takeOffAll: (viewer: Viewer, slaveId: number) => request<Roster>(`/api/me/slaves/${slaveId}/equipment`, { method: 'DELETE', viewer, keepalive: true }),
  /** Sells an item for good. Repeating it answers with the same gold and pays nothing more. */
  sell: (viewer: Viewer, itemId: number) => request<{ gold: number }>(`/api/me/items/${itemId}/sale`, { method: 'POST', viewer }),
  auctions: (viewer: Viewer | null, f: Filters) =>
    request<{ auctions: Auction[] }>(auctionsPath(f), { viewer }).then((r) => r.auctions),
  placeBid: (viewer: Viewer, auctionId: number, amount: number) =>
    once(`bid:${viewer.id}:${auctionId}:${amount}`, (idempotencyKey) =>
      request<BidResponse>(`/api/auctions/${auctionId}/bids`, { method: 'POST', viewer, body: { amount }, idempotencyKey }),
    ),
  /** Ends an auction at once; for test players only. */
  settleNow: (viewer: Viewer, auctionId: number) => request<null>(`/api/auctions/${auctionId}/settle`, { method: 'POST', viewer }),
  dungeon: (viewer: Viewer) => request<Dungeon>('/api/me/dungeon', { viewer }),
  takeStarter: (viewer: Viewer) => request<Dungeon>('/api/me/dungeon/starter', { method: 'POST', viewer }),
  /** Remembers the slaves, front to back, for the next fight; safe to repeat. */
  saveTeam: (viewer: Viewer, team: number[]) => request<Dungeon>('/api/me/dungeon/team', { method: 'PUT', viewer, body: { team }, keepalive: true }),
  /** Sends the slaves, front to back, to the next floor. */
  fight: (viewer: Viewer, floor: number, team: number[]) =>
    once(`fight:${viewer.id}:${floor}:${team.join()}`, (idempotencyKey) =>
      request<FightResult>('/api/me/dungeon/fights', { method: 'POST', viewer, body: { floor, team }, idempotencyKey }),
    ),
  /** Sends the slaves to a floor that is already beaten. */
  startExpedition: (viewer: Viewer, floor: number, team: number[]) =>
    once(`expedition:${viewer.id}:${floor}:${team.join()}`, (idempotencyKey) =>
      request<FightResult>('/api/me/dungeon/expeditions', { method: 'POST', viewer, body: { floor, team }, idempotencyKey }),
    ),
}
