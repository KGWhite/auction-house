import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, api, auctionsPath, newIdempotencyKey } from './api'
import { formatWait, parseAmount, secondsAgo } from './format'
import { authModeFromPath, redirectFor, viewFromHash } from './view'
import { bidAcceptedMessage, bidErrorMessage, bracketLabel, errorMessage } from './labels'

afterEach(() => vi.unstubAllGlobals())

const dev = (id: number) => ({ id, impersonated: true })

function stubFetch(status: number, body: unknown) {
  const fn = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => new Response(JSON.stringify(body), { status }))
  vi.stubGlobal('fetch', fn)
  return fn
}

describe('format helpers', () => {
  it('parses only positive integers', () => {
    expect(parseAmount('1050')).toBe(1050)
    expect(parseAmount(' 1,050 ')).toBe(1050)
    for (const bad of ['', '0', '-5', '10.5', 'abc', '1e3']) expect(parseAmount(bad)).toBeNull()
  })
  it('computes whole seconds since the last update', () => {
    expect(secondsAgo(1000, 4500)).toBe(3)
    expect(secondsAgo(5000, 4000)).toBe(0)
  })
  it('formats the wait for the next supply', () => {
    expect([1, 59, 60, 61, 3600, 14399, 14400].map(formatWait)).toEqual([
      '1 秒', '59 秒', '1 分', '2 分', '1 小時', '4 小時', '4 小時',
    ])
    expect(formatWait(3 * 3600 + 59 * 60)).toBe('3 小時 59 分')
  })
  it('labels level brackets', () => expect(bracketLabel(2)).toBe('20–29 級'))
})

describe('error messages', () => {
  it('maps API error codes to Chinese messages', () => {
    expect(errorMessage(new ApiError(409, 'bid_too_low', 'x', 1103))).toContain('1,103')
    expect(errorMessage(new ApiError(409, 'already_top_bidder', 'x'))).toBe('你已經是最高出價者')
    expect(errorMessage(new ApiError(429, 'too_many_registrations', 'x'))).toContain('太多帳號')
    expect(errorMessage(new ApiError(410, 'auction_ended', 'x'))).toBe('拍賣已結束')
    expect(errorMessage(new ApiError(422, 'insufficient_gold', 'x'))).toContain('可用金幣不足')
    expect(errorMessage(new ApiError(422, 'level_bracket_mismatch', 'x'))).toContain('等級區間')
    expect(errorMessage(new ApiError(404, 'auction_not_found', 'x'))).toBe('找不到這場拍賣')
    expect(errorMessage(new ApiError(0, 'network_error', 'x'))).toContain('網路')
    expect(errorMessage(new ApiError(500, 'weird', 'x'))).toContain('weird')
    expect(errorMessage(new Error('boom'))).toContain('未知')
  })
})

describe('bid messages', () => {
  const res = { bid_id: 1, auction_id: 7, amount: 1000, current_price: 1000, min_next_bid: 1050, replayed: true }
  it('says when a retried bid has been outbid', () => {
    expect(bidAcceptedMessage(res)).toBe('出價成功：1,000')
    expect(bidAcceptedMessage({ ...res, current_price: 1100 })).toContain('已被超越')
  })
  it('invites a retry only when the outcome is unknown', () => {
    expect(bidErrorMessage(new ApiError(504, 'unknown_error', 'x'))).toContain('再試一次')
    expect(bidErrorMessage(new ApiError(422, 'insufficient_gold', 'x'))).toContain('可用金幣不足')
  })
})

describe('views', () => {
  it('reads the view from the URL', () => {
    expect(['', '#auctions', '#slaves', '#dungeon', '#inbox', '#nonsense', '#toString'].map(viewFromHash)).toEqual([
      'auctions', 'auctions', 'slaves', 'dungeon', 'inbox', 'auctions', 'auctions',
    ])
  })
  it('knows the pages in front of the game', () => {
    expect(['/login', '/register', '/login/', '/', '/index.html', '/login/x'].map(authModeFromPath)).toEqual([
      'login', 'register', 'login', null, null, null,
    ])
  })
  it('sends visitors to the login page and players to the game, keeping the view', () => {
    expect(redirectFor(false, '/', '#dungeon')).toBe('/login#dungeon')
    expect(redirectFor(true, '/login', '#dungeon')).toBe('/#dungeon')
    expect(redirectFor(true, '/register', '')).toBe('/')
  })
  it('leaves everybody who is in the right place alone', () => {
    expect(redirectFor(false, '/login', '#dungeon')).toBeNull()
    expect(redirectFor(false, '/register', '')).toBeNull()
    expect(redirectFor(true, '/', '#slaves')).toBeNull()
  })
})

describe('api client', () => {
  it('takes equipment off with an explicit null', async () => {
    const fetchMock = stubFetch(200, { slaves: [], equipment: [] })
    await api.wear(dev(3), 9, null)
    expect(fetchMock.mock.calls[0][0]).toBe('/api/me/equipment/9')
    expect(fetchMock.mock.calls[0][1]).toMatchObject({ method: 'PUT', body: '{"slave_id":null}' })
  })

  it('takes everything off one slave', async () => {
    const fetchMock = stubFetch(200, { slaves: [], equipment: [] })
    await api.takeOffAll(dev(3), 12)
    expect(fetchMock.mock.calls[0][0]).toBe('/api/me/slaves/12/equipment')
    expect(fetchMock.mock.calls[0][1]).toMatchObject({ method: 'DELETE' })
  })

  it('builds the auction list query', () => {
    expect(auctionsPath({ bracket: 2, type: 'ring', sort: 'price_asc' })).toBe('/api/auctions?bracket=2&type=ring&sort=price_asc')
    expect(auctionsPath({ bracket: 'all', type: '', sort: 'ending' })).toBe('/api/auctions?sort=ending')
  })

  it('generates a fresh idempotency key once a bid has succeeded', async () => {
    const fetchMock = stubFetch(200, { bid_id: 1, auction_id: 7, amount: 1000, current_price: 1000, min_next_bid: 1050, replayed: false })
    await api.placeBid(dev(3), 7, 1000)
    await api.placeBid(dev(3), 7, 1000)
    const keys = fetchMock.mock.calls.map((c) => (c[1] as RequestInit).headers as Record<string, string>).map((h) => h['Idempotency-Key'])
    expect(keys).toHaveLength(2)
    expect(keys[0]).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/)
    expect(keys[0]).not.toBe(keys[1])
    const init = fetchMock.mock.calls[0][1] as RequestInit
    expect((init.headers as Record<string, string>)['X-Dev-User-Id']).toBe('3')
    expect(init.body).toBe('{"amount":1000}')
  })

  it('sends the impersonation header only when impersonating', async () => {
    const fetchMock = stubFetch(200, {})
    await api.me({ id: 3, impersonated: false })
    await api.me(dev(3))
    const sent = fetchMock.mock.calls.map((c) => (c[1]!.headers as Record<string, string>)['X-Dev-User-Id'])
    expect(sent).toEqual([undefined, '3'])
  })

  it('accepts the empty response of a logout', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })))
    await expect(api.logout()).resolves.toBeNull()
  })

  // Bids the same amount twice; the first attempt gets the given outcome.
  async function keysAfterFirst(first: () => Promise<Response>, auctionId: number) {
    const ok = { bid_id: 1, auction_id: auctionId, amount: 1000, current_price: 1000, min_next_bid: 1050, replayed: false }
    const fn = vi
      .fn(async (_input: RequestInfo | URL, _init?: RequestInit) => new Response(JSON.stringify(ok)))
      .mockImplementationOnce(first)
    vi.stubGlobal('fetch', fn)
    await expect(api.placeBid(dev(3), auctionId, 1000)).rejects.toBeInstanceOf(ApiError)
    await api.placeBid(dev(3), auctionId, 1000)
    return fn.mock.calls.map((c) => (c[1]!.headers as Record<string, string>)['Idempotency-Key'])
  }

  it('reuses the key when the outcome of the first attempt is unknown', async () => {
    const network = await keysAfterFirst(async () => { throw new TypeError('failed') }, 20)
    expect(network[1]).toBe(network[0])
    const gateway = await keysAfterFirst(async () => new Response('<html>', { status: 504 }), 21)
    expect(gateway[1]).toBe(gateway[0])
  })

  it('uses a new key after a definitive rejection', async () => {
    const keys = await keysAfterFirst(async () => new Response('{"error":{"code":"insufficient_gold"}}', { status: 422 }), 22)
    expect(keys[1]).not.toBe(keys[0])
  })

  it('does not share an unresolved key with another amount', async () => {
    const fn = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit): Promise<Response> => { throw new TypeError('failed') })
    vi.stubGlobal('fetch', fn)
    await api.placeBid(dev(3), 23, 1000).catch(() => {})
    await api.placeBid(dev(3), 23, 1100).catch(() => {})
    const keys = fn.mock.calls.map((c) => (c[1]!.headers as Record<string, string>)['Idempotency-Key'])
    expect(keys[1]).not.toBe(keys[0])
  })

  it('exposes min_next_bid from a 409 bid_too_low response', async () => {
    stubFetch(409, { error: { code: 'bid_too_low', message: 'too low', min_next_bid: 1103 } })
    const err = await api.placeBid(dev(1), 1, 5).catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 409, code: 'bid_too_low', minNextBid: 1103 })
  })

  it('turns network failures into an ApiError', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('failed') }))
    await expect(api.me(dev(1))).rejects.toMatchObject({ code: 'network_error' })
  })

  it('newIdempotencyKey is unique', () => {
    expect(new Set(Array.from({ length: 50 }, newIdempotencyKey)).size).toBe(50)
  })
})
