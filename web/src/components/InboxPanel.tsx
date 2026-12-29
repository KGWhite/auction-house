import type { InboxItem } from '../types'
import { formatDateTime, formatGold } from '../format'
import { itemTypeLabel } from '../labels'
import { ItemArt } from './ItemArt'

export function InboxPanel({ items }: { items: InboxItem[] }) {
  return (
    <section id="inbox" className="slab scroll-mt-4">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 bg-wine px-4 py-2.5">
        <h2 className="font-serif text-lg text-[#ffe6ae]">包裹</h2>
        <p className="text-xs text-[#e6c99a]">得標花費 1 金幣，獲得 1 經驗</p>
      </div>
      {items.length === 0 ? (
        <p className="px-4 py-8 text-center text-sm text-ink-soft">目前沒有物品，去拍賣行得標吧！</p>
      ) : (
        <ul className="divide-y divide-[#dccdaf]" data-testid="inbox-list">
          {items.map((it) => (
            <li key={it.id} className="grid grid-cols-[auto_1fr] items-center gap-x-4 gap-y-0.5 px-4 py-3 text-sm sm:grid-cols-[auto_minmax(10rem,auto)_1fr_auto] sm:gap-x-6">
              {it.item ? <ItemArt item={it.item} className="row-span-3 h-16 w-14 sm:row-span-1" /> : <span className="row-span-3 w-14 sm:row-span-1" />}
              <div>
                <span className="font-serif text-base">{it.item?.name ?? '（物品）'}</span>
                {it.item && (
                  <span className="ml-2 text-xs text-ink-soft sm:ml-0 sm:block">
                    {itemTypeLabel(it.item.type)} · {it.item.level} 級
                  </span>
                )}
              </div>
              <div className="tabular-nums text-ink-soft">
                花費 <span className="font-bold text-ink">{it.price_paid === null ? '—' : formatGold(it.price_paid)}</span> 金幣
              </div>
              <div className="text-xs text-ink-soft">{formatDateTime(it.created_at)}</div>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
