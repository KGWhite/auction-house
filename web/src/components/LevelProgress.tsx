import type { Me } from '../types'
import { formatGold } from '../format'

/** The player's level and the experience towards the next one. */
export function LevelProgress({ level, xp }: { level: number; xp: Me['xp'] }) {
  return (
    <div className="flex w-full items-center gap-2.5 text-sm sm:w-auto" data-testid="level">
      <span className="text-base font-bold whitespace-nowrap text-gold">{level} 級</span>
      {xp.needed === null ? (
        <span className="text-[#e6c99a]">已達最高等級</span>
      ) : (
        <>
          <span
            role="progressbar"
            aria-label="升級進度"
            aria-valuemin={0}
            aria-valuemax={xp.needed}
            aria-valuenow={xp.current}
            className="h-2.5 min-w-16 flex-1 overflow-hidden rounded-xs bg-black/40 ring-1 ring-gold-dark sm:w-32 sm:flex-none"
          >
            <span className="block h-full bg-gold" style={{ width: `${(100 * xp.current) / xp.needed}%` }} />
          </span>
          <span className="whitespace-nowrap tabular-nums text-[#e6c99a]">
            經驗 {formatGold(xp.current)} / {formatGold(xp.needed)}
          </span>
        </>
      )}
    </div>
  )
}
