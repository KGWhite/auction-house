import { useCallback, useEffect, useRef, useState } from 'react'
import { formatGold } from './format'
import type { Auction, AuctionChange, InboxItem, Me } from './types'

export interface Notice {
  id: string // a newer notice about the same thing replaces the older one
  kind: 'outbid' | 'won' | 'level' | 'sold'
  title: string
  text: string
  newBracket?: number // reached with this level
  slaveId?: number // the one slave that was won
}

const MAX_NOTICES = 4

/** The auctions the viewer was last seen leading, with the amount that is frozen for each. */
export type Leads = Map<number, { name: string; price: number }>

function outbid(leads: Leads, a: Pick<Auction, 'id' | 'current_price' | 'top_bidder_name'>): Notice[] {
  const lead = leads.get(a.id)
  // Prices only rise, so a price that is not higher is merely older than the lead.
  if (!lead || a.current_price <= lead.price) return []
  leads.delete(a.id)
  return [
    {
      id: `outbid-${a.id}`,
      kind: 'outbid',
      title: `你在「${lead.name}」已被超越`,
      text: `${a.top_bidder_name ?? '其他玩家'} 出價 ${formatGold(a.current_price)}，你凍結的 ${formatGold(lead.price)} 金幣已退回`,
    },
  ]
}

/** Learns from a fetched list which auctions the viewer leads; returns a notice for each lead lost since. */
export function noticesFromRows(leads: Leads, rows: Auction[]): Notice[] {
  return rows.flatMap((a) => {
    if (!a.is_mine) return outbid(leads, a)
    leads.set(a.id, { name: a.item.name, price: a.current_price })
    return []
  })
}

/** The same for pushed changes, which also cover auctions that the current filters hide. */
export function noticesFromChanges(leads: Leads, changes: AuctionChange[], viewerName: string | null): Notice[] {
  return changes.flatMap((c) => {
    const lead = leads.get(c.id)
    if (!lead || c.top_bidder_name !== viewerName) return outbid(leads, c)
    if (c.status !== 'active') leads.delete(c.id)
    else if (c.current_price > lead.price) lead.price = c.current_price
    return []
  })
}

/** One notice for everything won since the inbox was last seen. */
export function noticesFromInbox(seen: ReadonlySet<number>, items: InboxItem[]): Notice[] {
  const won = items.filter((it) => !seen.has(it.id) && it.price_paid !== null)
  if (won.length === 0) return []
  const spent = formatGold(won.reduce((sum, it) => sum + (it.price_paid ?? 0), 0))
  const title = won.length === 1 ? `得標！你買到「${won[0].item?.name ?? '物品'}」` : `得標！你買到 ${won.length} 件物品`
  const only = won.length === 1 ? won[0].item : null
  const slaveId = only?.type === 'slave' ? only.id : undefined
  return [{ id: `won-${won[0].id}`, kind: 'won', title, text: `花費 ${spent} 金幣，已放入包裹`, slaveId }]
}

/** What a level-up brings, or nothing when the level has not risen. */
export function noticesFromLevel(before: Me, after: Me): Notice[] {
  if (after.level <= before.level) return []
  const supply = `每次補給提高到 ${formatGold(after.supply.amount)} 金幣`
  return [
    {
      id: 'level',
      kind: 'level',
      title: `升到 ${after.level} 級！`,
      text: after.xp.needed === null ? `${supply}，你已達最高等級` : supply,
      newBracket: after.level_bracket > before.level_bracket ? after.level_bracket : undefined,
    },
  ]
}

/**
 * Notices about lost leads, won auctions, level-ups and what was sold. `rows`, `inbox` and `me`
 * must belong to the viewer; pass undefined while they are loading.
 */
export function useNotices(
  viewerId: number | undefined,
  viewerName: string | null,
  rows: Auction[] | undefined,
  inbox: InboxItem[] | undefined,
  me: Me | undefined,
) {
  const [notices, setNotices] = useState<Notice[]>([])
  const leads = useRef<Leads>(new Map())
  const seen = useRef<Set<number> | null>(null)
  const lastMe = useRef<Me | null>(null)

  const add = useCallback((added: Notice[]) => {
    if (added.length === 0) return
    const ids = new Set(added.map((n) => n.id))
    setNotices((old) => [...old.filter((n) => !ids.has(n.id)), ...added].slice(-MAX_NOTICES))
  }, [])

  // Must stay before the effects that read the new viewer's data.
  useEffect(() => {
    leads.current = new Map()
    seen.current = null
    lastMe.current = null
    setNotices([])
  }, [viewerId])

  useEffect(() => {
    if (viewerId === undefined || !rows) return
    add(noticesFromRows(leads.current, rows))
    // Leading again: the notice about the lost lead is no longer true.
    const led = new Set(rows.filter((a) => a.is_mine).map((a) => `outbid-${a.id}`))
    setNotices((old) => (old.some((n) => led.has(n.id)) ? old.filter((n) => !led.has(n.id)) : old))
  }, [viewerId, rows, add])

  useEffect(() => {
    if (viewerId === undefined || !inbox) return
    // What is there at first is old news.
    if (seen.current) add(noticesFromInbox(seen.current, inbox))
    seen.current = new Set(inbox.map((it) => it.id))
  }, [viewerId, inbox, add])

  useEffect(() => {
    if (viewerId === undefined || !me) return
    if (lastMe.current) add(noticesFromLevel(lastMe.current, me))
    lastMe.current = me
  }, [viewerId, me, add])

  const onChanges = useCallback(
    (changes: AuctionChange[]) => add(noticesFromChanges(leads.current, changes, viewerName)),
    [viewerName, add],
  )
  const onSold = useCallback((name: string, gold: number) => add([{ id: 'sold', kind: 'sold', title: `已賣出「${name}」`, text: `獲得 ${formatGold(gold)} 金幣` }]), [add])
  const dismiss = useCallback((notice: Notice) => setNotices((old) => old.filter((n) => n !== notice)), [])

  return { notices, onChanges, onSold, dismiss }
}
