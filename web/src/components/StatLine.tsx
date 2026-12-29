import { STAT_KEYS, STAT_LABELS } from '../labels'
import type { Stats } from '../types'

/** The stats that an item has, on one line. */
export function StatLine({ stats }: { stats: Stats }) {
  return (
    <div className="flex flex-wrap gap-x-2.5 text-xs tabular-nums">
      {STAT_KEYS.filter((k) => stats[k] > 0).map((k) => (
        <span key={k} className="whitespace-nowrap">
          <span className="text-ink-soft">{STAT_LABELS[k]}</span> <span className="font-bold">{stats[k]}</span>
        </span>
      ))}
    </div>
  )
}

/** What the stats would gain or lose by wearing `next` instead of `current`. */
export function StatChange({ current, next }: { current: Stats | undefined; next: Stats }) {
  const changes = STAT_KEYS.map((k) => ({ k, by: next[k] - (current?.[k] ?? 0) })).filter((c) => c.by !== 0)
  return (
    <div className="flex flex-wrap gap-x-2.5 text-xs font-bold tabular-nums">
      {changes.length === 0 && <span className="font-normal text-ink-soft">數值相同</span>}
      {changes.map(({ k, by }) => (
        <span key={k} className={`whitespace-nowrap ${by > 0 ? 'text-laurel' : 'text-pompeii'}`}>
          {STAT_LABELS[k]} {by > 0 ? `+${by}` : `−${-by}`}
        </span>
      ))}
    </div>
  )
}
