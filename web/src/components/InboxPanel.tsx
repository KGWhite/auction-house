import { useState } from 'react'
import type { InboxItem, Roster, Viewer } from '../types'
import { formatDateTime, formatGold } from '../format'
import { itemTypeLabel } from '../labels'
import { ItemArt } from './ItemArt'
import { SellDialog } from './SellDialog'
import { StatLine } from './StatLine'

interface Props {
  viewer: Viewer
  items: InboxItem[]
  roster: Roster | undefined
  onShowSlave: (id: number) => void
  onSold: (name: string, gold: number) => void
}

export function InboxPanel({ viewer, items, roster, onShowSlave, onSold }: Props) {
  const [selling, setSelling] = useState<InboxItem | null>(null)
  const wornBy = new Map(roster?.equipment.map((e) => [e.id, roster.slaves.find((s) => s.id === e.slave_id)]))
  return (
    <section className="slab">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 bg-wine px-4 py-2.5">
        <h2 className="font-serif text-lg text-[#ffe6ae]">包裹</h2>
        <p className="text-xs text-[#e6c99a]">得標花費 1 金幣，獲得 1 經驗</p>
      </div>
      {items.length === 0 ? (
        <p className="px-4 py-8 text-center text-sm text-ink-soft">目前沒有物品，去拍賣行得標吧！</p>
      ) : (
        <ul className="divide-y divide-[#dccdaf]" data-testid="inbox-list">
          {items.map((it) => (
            <li key={it.id} className="grid grid-cols-[auto_1fr] items-center gap-x-4 gap-y-0.5 px-4 py-3 text-sm sm:grid-cols-[auto_minmax(14rem,auto)_1fr_auto_10rem] sm:gap-x-6">
              {it.item ? <ItemArt item={it.item} className="row-span-4 h-16 w-14 sm:row-span-1" /> : <span className="row-span-4 w-14 sm:row-span-1" />}
              <div>
                <span className="font-serif text-base">{it.item?.name ?? '（物品）'}</span>
                {it.item && (
                  <span className="ml-2 text-xs text-ink-soft sm:ml-0 sm:block">
                    {itemTypeLabel(it.item.type)} · {it.item.level} 級
                  </span>
                )}
                {it.item && <StatLine stats={it.item.stats} />}
                {it.item?.type === 'slave' && (
                  <button type="button" className="cursor-pointer text-xs font-medium text-pompeii underline" onClick={() => onShowSlave(it.item!.id)}>
                    前往穿戴裝備
                  </button>
                )}
                {it.item && wornBy.get(it.item.id) && <div className="text-xs font-medium text-laurel">穿在{wornBy.get(it.item.id)!.name}身上</div>}
              </div>
              <div className="tabular-nums text-ink-soft">
                花費 <span className="font-bold text-ink">{it.price_paid === null ? '—' : formatGold(it.price_paid)}</span> 金幣
              </div>
              <div className="text-xs text-ink-soft">{formatDateTime(it.created_at)}</div>
              <div className="text-xs text-ink-soft sm:text-right">
                {it.sell_price === null ? (
                  it.auction_id === null && '免費的奴隸不能賣出'
                ) : it.item && wornBy.get(it.item.id) ? (
                  `卸下後可賣 ${formatGold(it.sell_price)} 金幣`
                ) : (
                  roster && (
                    <button type="button" className="btn-plain mt-1.5 px-4 py-2 text-sm sm:mt-0" aria-label={`賣出${it.item?.name}，${formatGold(it.sell_price)} 金幣`} onClick={() => setSelling(it)}>
                      賣 {formatGold(it.sell_price)} 金幣
                    </button>
                  )
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
      {selling?.item && selling.sell_price !== null && roster && (
        <SellDialog viewer={viewer} item={selling.item} price={selling.sell_price} roster={roster} onSold={onSold} onClose={() => setSelling(null)} />
      )}
    </section>
  )
}
