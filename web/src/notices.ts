import { useCallback, useEffect, useRef, useState } from 'react'
import { formatGold } from './format'
import type { Auction, AuctionChange, InboxItem } from './types'

export interface Notice {
  id: string // a newer notice about the same thing replaces the older one
  kind: 'outbid' | 'won'
  title: string
  text: string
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
  return [{ id: `won-${won[0].id}`, kind: 'won', title, text: `花費 ${spent} 金幣，已放入包裹` }]
}

/**
 * Notices about lost leads and won auctions. `rows` and `inbox` must belong to
 * the viewer; pass undefined while they are loading.
 */
export function useNotices(viewerId: number | undefined, viewerName: string | null, rows: Auction[] | undefined, inbox: InboxItem[] | undefined) {
  const [notices, setNotices] = useState<Notice[]>([])
  const leads = useRef<Leads>(new Map())
  const seen = useRef<Set<number> | null>(null)

  const add = useCallback((added: Notice[]) => {
    if (added.length === 0) return
    const ids = new Set(added.map((n) => n.id))
    setNotices((old) => [...old.filter((n) => !ids.has(n.id)), ...added].slice(-MAX_NOTICES))
  }, [])

  // Must stay before the effects that read the new viewer's data.
  useEffect(() => {
    leads.current = new Map()
    seen.current = null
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

  const onChanges = useCallback(
    (changes: AuctionChange[]) => add(noticesFromChanges(leads.current, changes, viewerName)),
    [viewerName, add],
  )
  const dismiss = useCallback((notice: Notice) => setNotices((old) => old.filter((n) => n !== notice)), [])

  return { notices, onChanges, dismiss }
}
