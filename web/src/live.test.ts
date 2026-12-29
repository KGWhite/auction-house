import { describe, expect, it } from 'vitest'
import { applyChanges, eventsPath, reconnectDelay } from './live'
import type { Auction, AuctionChange } from './types'

const row = (id: number, over: Partial<Auction> = {}): Auction => ({
  id,
  item: { name: '劍', type: 'weapon', level: 15, stats: { attack: 100, defense: 0, agility: 0 } },
  level_bracket: 1,
  current_price: 1000,
  min_next_bid: 1000,
  top_bidder_name: null,
  is_mine: false,
  i_have_bid: false,
  has_bids: false,
  time_band: 'medium',
  status: 'active',
  ...over,
})
const change = (id: number, over: Partial<AuctionChange> = {}): AuctionChange => ({
  id,
  current_price: 1000,
  min_next_bid: 1050,
  top_bidder_name: 'Bob',
  time_band: 'medium',
  status: 'active',
  ...over,
})
const apply = (rows: Auction[], changes: AuctionChange[], sort: 'ending' | 'price_asc' | 'price_desc' = 'ending') =>
  applyChanges(rows, new Map(changes.map((c) => [c.id, c])), 'Alice', sort)

describe('applyChanges', () => {
  it('takes over a first bid at the start price', () => {
    expect(apply([row(1)], [change(1)])[0]).toMatchObject({ has_bids: true, min_next_bid: 1050, top_bidder_name: 'Bob', is_mine: false, i_have_bid: false })
  })
  it('knows the viewer’s own bids, also after being outbid', () => {
    const mine = apply([row(1)], [change(1, { top_bidder_name: 'Alice' })])
    expect(mine[0]).toMatchObject({ is_mine: true, i_have_bid: true })
    const outbid = apply(mine, [change(1, { current_price: 1100, min_next_bid: 1155 })])
    expect(outbid[0]).toMatchObject({ current_price: 1100, is_mine: false, i_have_bid: true })
  })
  it('ignores a change that is older than the list', () => {
    const newer = row(1, { has_bids: true, current_price: 2000, min_next_bid: 2100, top_bidder_name: 'Alice', is_mine: true, i_have_bid: true, time_band: 'short' })
    expect(apply([newer], [change(1)])[0]).toEqual(newer)
  })
  it('removes ended auctions and leaves other rows alone', () => {
    const other = row(2)
    const out = apply([row(1), other], [change(1, { status: 'settled' }), change(3)])
    expect(out).toHaveLength(1)
    expect(out[0]).toBe(other)
  })
  it('updates the time band without a bid', () => {
    expect(apply([row(1)], [change(1, { top_bidder_name: null, min_next_bid: 1000, time_band: 'very_short' })])[0]).toMatchObject({ time_band: 'very_short', has_bids: false })
  })
  it('keeps a list sorted by price in order', () => {
    const rows = [row(1), row(2, { current_price: 1020 })]
    const bid = [change(1, { current_price: 1500 })]
    expect(apply(rows, bid, 'price_asc').map((a) => a.id)).toEqual([2, 1])
    expect(apply(rows, bid, 'price_desc').map((a) => a.id)).toEqual([1, 2])
    expect(apply(rows, bid).map((a) => a.id)).toEqual([1, 2])
  })
})

describe('stream connection', () => {
  it('backs off up to a limit and never returns at once', () => {
    expect([0, 1, 2, 10].map((n) => reconnectDelay(n, 1))).toEqual([1000, 2000, 4000, 30000])
    expect(reconnectDelay(0, 0)).toBe(500)
  })
  it('names the player only when impersonating', () => {
    expect(eventsPath(null)).toBe('/api/events')
    expect(eventsPath({ id: 3, impersonated: false })).toBe('/api/events')
    expect(eventsPath({ id: 3, impersonated: true })).toBe('/api/events?dev_user_id=3')
  })
})
