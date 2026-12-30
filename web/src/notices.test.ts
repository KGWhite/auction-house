import { describe, expect, it } from 'vitest'
import { noticesFromChanges, noticesFromInbox, noticesFromLevel, noticesFromRows, type Leads } from './notices'
import type { Auction, AuctionChange, InboxItem, Me } from './types'

const row = (over: Partial<Auction> = {}): Auction => ({
  id: 1,
  item: { name: '短劍', type: 'weapon', level: 5, stats: { attack: 1, defense: 0, agility: 0 } },
  level_bracket: 0,
  current_price: 1500,
  min_next_bid: 1575,
  top_bidder_name: 'Alice',
  is_mine: true,
  i_have_bid: true,
  has_bids: true,
  time_band: 'medium',
  status: 'active',
  ...over,
})
const change = (over: Partial<AuctionChange> = {}): AuctionChange => ({
  id: 1,
  current_price: 2000,
  min_next_bid: 2100,
  top_bidder_name: 'Bob',
  time_band: 'medium',
  status: 'active',
  ...over,
})
const leading = (): Leads => {
  const leads: Leads = new Map()
  expect(noticesFromRows(leads, [row()])).toEqual([])
  return leads
}
const item = (id: number, over: Partial<InboxItem> = {}): InboxItem => ({
  id,
  message: '',
  created_at: '2026-01-01T00:00:00Z',
  auction_id: id,
  item: { id, name: `物品${id}`, type: 'ring', level: 5, stats: { attack: 1, defense: 0, agility: 0 } },
  price_paid: 1000,
  sell_price: 250,
  ...over,
})

describe('outbid notices', () => {
  it('reports a lost lead once, with the refunded amount', () => {
    const leads = leading()
    const [n] = noticesFromChanges(leads, [change()], 'Alice')
    expect(n).toMatchObject({ kind: 'outbid', title: '你在「短劍」已被超越', text: 'Bob 出價 2,000，你凍結的 1,500 金幣已退回' })
    expect(noticesFromChanges(leads, [change({ current_price: 2500 })], 'Alice')).toEqual([])
    expect(noticesFromRows(leads, [row({ is_mine: false, current_price: 2500 })])).toEqual([])
  })
  it('finds a lead lost while the stream was down from the next list', () => {
    expect(noticesFromRows(leading(), [row({ is_mine: false, current_price: 2000, top_bidder_name: 'Bob' })])).toHaveLength(1)
  })
  it('ignores a change that is older than the lead', () => {
    const leads = leading()
    expect(noticesFromChanges(leads, [change({ current_price: 1400 })], 'Alice')).toEqual([])
    expect(leads.has(1)).toBe(true)
  })
  it('says nothing about auctions the viewer does not lead, or wins', () => {
    expect(noticesFromChanges(new Map(), [change()], 'Alice')).toEqual([])
    const leads = leading()
    expect(noticesFromChanges(leads, [change({ current_price: 1500, top_bidder_name: 'Alice', status: 'settled' })], 'Alice')).toEqual([])
    expect(leads.size).toBe(0)
  })
})

describe('won notices', () => {
  it('reports only new items', () => {
    expect(noticesFromInbox(new Set([1]), [item(1)])).toEqual([])
    expect(noticesFromInbox(new Set([1]), [item(2), item(1)])).toMatchObject([{ kind: 'won', title: '得標！你買到「物品2」', text: '花費 1,000 金幣，已放入包裹' }])
  })
  it('leads to a slave that was won', () => {
    const slave = item(2, { item: { ...item(2).item!, type: 'slave' } })
    expect(noticesFromInbox(new Set(), [slave])).toMatchObject([{ slaveId: 2 }])
    expect(noticesFromInbox(new Set(), [slave, item(1)])[0].slaveId).toBeUndefined()
  })
  it('combines several wins', () => {
    expect(noticesFromInbox(new Set(), [item(2), item(1)])).toMatchObject([{ title: '得標！你買到 2 件物品', text: '花費 2,000 金幣，已放入包裹' }])
  })
})

describe('level-up notices', () => {
  const me = (level: number, needed: number | null = 1000): Me => ({
    id: 1,
    name: 'Alice',
    level,
    level_bracket: Math.floor(level / 10),
    gold_available: 0,
    gold_frozen: 0,
    inbox_count: 0,
    tester: false,
    xp: { current: 0, needed },
    supply: { amount: 500 + 100 * level, wait_seconds: 0, interval_seconds: 14400 },
  })
  it('says nothing while the level stays the same', () => {
    expect(noticesFromLevel(me(7), me(7))).toEqual([])
  })
  it('offers the next bracket only when it was reached', () => {
    expect(noticesFromLevel(me(7), me(9))).toMatchObject([{ kind: 'level', title: '升到 9 級！', text: '每次補給提高到 1,400 金幣', newBracket: undefined }])
    expect(noticesFromLevel(me(9), me(10))).toMatchObject([{ newBracket: 1 }])
  })
  it('mentions the last level', () => {
    expect(noticesFromLevel(me(58), me(59, null))[0].text).toContain('最高等級')
  })
})
