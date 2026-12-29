import type { Filters, SortKey } from '../types'
import { ITEM_TYPES, SORT_LABELS, bracketLabel, itemTypeLabel } from '../labels'

const BRACKETS = [0, 1, 2, 3, 4, 5]

interface Props {
  filters: Filters
  live: boolean
  secondsSinceUpdate: number | null
  onChange: (f: Filters) => void
}

const selectClass = 'field min-w-0 px-2 py-2 text-sm sm:py-1.5'

export function FilterBar({ filters, live, secondsSinceUpdate, onChange }: Props) {
  return (
    <div className="slab grid grid-cols-2 gap-x-3 gap-y-2 px-4 py-3 sm:flex sm:flex-wrap sm:items-center sm:gap-x-5">
      <label className="flex flex-col gap-1 text-sm sm:flex-row sm:items-center sm:gap-2">
        <span className="font-medium text-ink-soft">等級區間</span>
        <select
          className={selectClass}
          value={String(filters.bracket)}
          onChange={(e) => onChange({ ...filters, bracket: e.target.value === 'all' ? 'all' : Number(e.target.value) })}
        >
          <option value="all">全部</option>
          {BRACKETS.map((b) => (
            <option key={b} value={b}>
              {bracketLabel(b)}
            </option>
          ))}
        </select>
      </label>

      <label className="flex flex-col gap-1 text-sm sm:flex-row sm:items-center sm:gap-2">
        <span className="font-medium text-ink-soft">物品類型</span>
        <select className={selectClass} value={filters.type} onChange={(e) => onChange({ ...filters, type: e.target.value })}>
          <option value="">全部</option>
          {ITEM_TYPES.map((t) => (
            <option key={t} value={t}>
              {itemTypeLabel(t)}
            </option>
          ))}
        </select>
      </label>

      <label className="flex flex-col gap-1 text-sm sm:flex-row sm:items-center sm:gap-2">
        <span className="font-medium text-ink-soft">排序</span>
        <select
          className={selectClass}
          value={filters.sort}
          onChange={(e) => onChange({ ...filters, sort: e.target.value as SortKey })}
        >
          {(Object.keys(SORT_LABELS) as SortKey[]).map((k) => (
            <option key={k} value={k}>
              {SORT_LABELS[k]}
            </option>
          ))}
        </select>
      </label>

      <span className="ml-auto flex items-center gap-2 self-end py-2 text-sm text-ink-soft sm:self-auto sm:py-0" data-testid="update-status">
        <span className={`size-2 shrink-0 rounded-full ${live ? 'bg-laurel' : 'bg-ember'}`} />
        {secondsSinceUpdate === null ? '載入中…' : live ? '即時更新中' : `重新連線中，${secondsSinceUpdate} 秒前更新`}
      </span>
    </div>
  )
}
