import { useEffect, useRef, useState } from 'react'
import { hpAfter } from '../dungeon'
import { formatGold } from '../format'
import type { Combatant, FightResult, Strike } from '../types'
import { ItemArt } from './ItemArt'
import { MonsterArt } from './MonsterArt'

const STRIKE_MS = 420

interface Props {
  result: FightResult
  /** Why the next fight cannot start, or null. */
  blocked: string | null
  /** The label of the button for the next fight; null when there is none. */
  again: string | null
  pending: boolean
  error: string | null
  onFight: () => void
  onClose: () => void
}

/** Plays back a fight that the server has already decided. */
export function BattleView({ result, blocked, again, pending, error, onFight, onClose }: Props) {
  const total = result.strikes.length
  const [shown, setShown] = useState(() => (window.matchMedia('(prefers-reduced-motion: reduce)').matches ? total : 0))
  const done = shown >= total
  useEffect(() => {
    if (done) return
    const id = setTimeout(() => setShown((n) => n + 1), STRIKE_MS)
    return () => clearTimeout(id)
  }, [shown, done])

  const top = useRef<HTMLElement>(null)
  useEffect(() => {
    // Some browsers return a promise here, which React would take for a cleanup function.
    void top.current?.scrollIntoView({ block: 'nearest' })
  }, [])

  const hp = hpAfter(result, shown)
  const last = shown > 0 ? result.strikes[shown - 1] : undefined
  const names = [...result.team, ...result.monsters].map((c) => c.name)
  const side = (members: Combatant[], from: number) => (
    <ul className="space-y-2">
      {members.map((c, i) => (
        <FighterCard key={from + i} fighter={c} hp={hp[from + i]} acting={!done && last?.by === from + i} hit={last?.at === from + i ? last : undefined} />
      ))}
    </ul>
  )

  return (
    <section ref={top} className="slab scroll-mt-16" data-testid="battle">
      <div className="flex items-baseline justify-between gap-x-4 bg-wine px-4 py-2.5">
        <h2 className="font-serif text-lg text-[#ffe6ae]">{result.expedition && '遠征 '}第 {result.floor} 層</h2>
        <p className="text-sm text-[#e6c99a] tabular-nums">第 {last?.round ?? 1} 回合</p>
      </div>
      <div className="grid grid-cols-2 gap-3 p-3 sm:gap-8 sm:p-5">
        <div>
          <h3 className="mb-2 text-sm font-bold text-ink-soft">我方</h3>
          {side(result.team, 0)}
        </div>
        <div>
          <h3 className="mb-2 text-right text-sm font-bold text-ink-soft">敵方</h3>
          {side(result.monsters, result.team.length)}
        </div>
      </div>
      <p className="min-h-12 px-4 text-center text-sm" data-testid="last-strike">
        {last && !done && <StrikeText strike={last} names={names} />}
      </p>
      {!done ? (
        <div className="px-4 pb-5 text-center">
          <button type="button" className="btn-plain px-6 py-2" onClick={() => setShown(total)}>
            直接看結果
          </button>
        </div>
      ) : (
        <div className={`border-t-4 px-4 py-5 text-center ${result.won ? 'border-laurel bg-[#e3ead3]' : 'border-pompeii bg-[#f3dccb]'}`}>
          <div role="status">
            <p className={`font-serif text-2xl ${result.won ? 'text-laurel' : 'text-pompeii'}`}>{result.won ? '勝利！' : '戰敗'}</p>
            <p className="mt-1">
              {result.won ? (
                <>
                  獲得 <strong className="tabular-nums">{formatGold(result.gold)}</strong> 金幣
                </>
              ) : hp.slice(0, result.team.length).some((n) => n > 0) ? (
                '時間到了還沒打倒對手。奴隸和裝備都沒有損失。'
              ) : (
                `奴隸和裝備都沒有損失。${result.expedition ? '換個順序、加強裝備，或改打低一點的樓層。' : '換個順序或加強裝備再來。'}`
              )}
            </p>
          </div>
          {error && (
            <p role="alert" className="mt-3 text-sm font-medium text-pompeii">
              {error}
            </p>
          )}
          {blocked && <p className="mt-3 text-sm text-ink-soft">{blocked}</p>}
          <div className="mt-4 flex flex-wrap justify-center gap-3">
            {again !== null && !blocked && (
              <button type="button" className="btn px-6 pt-2 pb-2.5" disabled={pending} onClick={onFight}>
                {again}
              </button>
            )}
            <button type="button" className="btn-plain px-6 py-2" onClick={onClose}>
              調整隊伍
            </button>
          </div>
        </div>
      )}
      {done && (
        <details className="border-t border-[#dccdaf] px-4 py-3 text-sm">
          <summary className="cursor-pointer font-medium">戰鬥經過</summary>
          <ol className="mt-2 max-h-80 space-y-1 overflow-y-auto">
            {result.strikes.map((s, i) => (
              <li key={i} className={s.round !== result.strikes[i - 1]?.round && i > 0 ? 'border-t border-[#dccdaf] pt-1' : ''}>
                <span className="mr-2 text-xs text-ink-soft tabular-nums">第 {s.round} 回合</span>
                <StrikeText strike={s} names={names} />
              </li>
            ))}
          </ol>
        </details>
      )}
    </section>
  )
}

function StrikeText({ strike: s, names }: { strike: Strike; names: string[] }) {
  return (
    <span>
      {names[s.by]}
      {s.again ? '再次攻擊' : '攻擊'}
      {names[s.at]}，
      {s.dodged ? (
        '被閃過'
      ) : (
        <>
          造成 <strong className="tabular-nums">{formatGold(s.damage)}</strong> 傷害
          {s.hp_left === 0 && '，將對方擊倒'}
          {s.netted && '，並用網纏住對方'}
        </>
      )}
    </span>
  )
}

function FighterCard({ fighter: f, hp, acting, hit }: { fighter: Combatant; hp: number; acting: boolean; hit: Strike | undefined }) {
  const down = hp <= 0
  return (
    <li
      className={`flex items-center gap-2 rounded-sm p-1.5 ring-inset sm:gap-3 sm:p-2 ${acting ? 'bg-[#f6dfae] ring-2 ring-gold-dark' : 'ring-1 ring-[#dccdaf]'} ${down ? 'opacity-45 grayscale' : ''}`}
    >
      {f.art ? <MonsterArt art={f.art} className="h-14 w-12 sm:h-20 sm:w-17" /> : <ItemArt item={{ name: f.name, type: 'slave' }} className="h-14 w-12 sm:h-20 sm:w-17" />}
      <div className="min-w-0 flex-1">
        <div className="text-sm leading-tight font-medium sm:text-base">{f.name}</div>
        <div className="mt-1 h-2.5 overflow-hidden rounded-xs bg-[#d3c3a2] ring-1 ring-edge" aria-hidden="true">
          <div
            className={`h-full transition-[width] duration-300 ${hp * 3 > f.hp ? 'bg-laurel' : 'bg-pompeii'}`}
            style={{ width: `${(100 * hp) / f.hp}%` }}
          />
        </div>
        <div className="mt-0.5 flex justify-between gap-1 text-xs tabular-nums">
          <span>
            {down ? '倒下' : formatGold(hp)}
            <span className="text-ink-soft max-sm:hidden"> / {formatGold(f.hp)}</span>
          </span>
          {hit && <span className={`font-bold ${hit.dodged ? 'text-laurel' : 'text-pompeii'}`}>{hit.dodged ? '閃避' : `−${formatGold(hit.damage)}`}</span>}
        </div>
      </div>
    </li>
  )
}
