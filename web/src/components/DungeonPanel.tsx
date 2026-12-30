import { useEffect, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api, isOutcomeUnknown } from '../api'
import { REGIONS } from '../art'
import { useGearChange, useSaveTeam, useTeam } from '../changes'
import { POSITIONS, TEAM_SIZE, expeditionTries, moveForward, parseChoice, toggleMember, type Choice } from '../dungeon'
import { formatGold, formatWait } from '../format'
import { KIND_RULES, errorMessage } from '../labels'
import type { Dungeon, DungeonSlave, FightResult, Viewer } from '../types'
import { restoreScroll } from '../view'
import { BattleView } from './BattleView'
import { ItemArt } from './ItemArt'
import { MonsterArt } from './MonsterArt'
import { StatLine } from './StatLine'

const FLOORS_PER_REGION = 10

type Mode = NonNullable<Choice['mode']>

/** Remembers the tab and floor while the browser tab is open. */
function useChoice(viewer: Viewer): [Choice, (change: Partial<Choice>) => void] {
  const key = `dungeon-choice:${viewer.id}`
  const [choice, setChoice] = useState(() => {
    try {
      return parseChoice(sessionStorage.getItem(key))
    } catch {
      return parseChoice(null) // storage may be blocked
    }
  })
  return [
    choice,
    (change) => {
      const next = { ...choice, ...change }
      setChoice(next)
      try {
        sessionStorage.setItem(key, JSON.stringify(next))
      } catch {
        // Then it lasts until the player leaves this view.
      }
    },
  ]
}

interface Props {
  viewer: Viewer
  dungeon: Dungeon | undefined
  secondsSinceUpdate: number
  failed: boolean
  onShowSlave: (id: number) => void
  onShowAuctions: (type: string) => void
}

export function DungeonPanel({ viewer, dungeon, secondsSinceUpdate, failed, onShowSlave, onShowAuctions }: Props) {
  const queryClient = useQueryClient()
  const key = ['dungeon', viewer]
  const { team = [], error: teamError } = useTeam(viewer, dungeon)
  const saveTeam = useSaveTeam(viewer)
  const changeTeam = (next: number[]) => saveTeam.mutate(next)
  const gearChange = useGearChange(viewer)
  useEffect(restoreScroll, [])

  // Climb to the next floor, or earn gold on one that is already beaten.
  const [choice, choose] = useChoice(viewer)

  const fight = useMutation({
    mutationFn: ({ mode, floor, ids }: { mode: Mode; floor: number; ids: number[] }) =>
      mode === 'climb' ? api.fight(viewer, floor, ids) : api.startExpedition(viewer, floor, ids),
    onSettled: () => queryClient.invalidateQueries({ queryKey: key }),
  })
  const starter = useMutation({
    mutationFn: () => api.takeStarter(viewer),
    onSuccess: (after) => queryClient.setQueryData(key, after),
    onError: () => queryClient.invalidateQueries({ queryKey: key }),
  })
  // The last report stays while the next fight is requested.
  const [battle, setBattle] = useState<{ id: number; result: FightResult } | null>(null)

  if (!dungeon) {
    return (
      <section className="slab">
        <Heading />
        <p className="px-4 py-10 text-center text-sm text-ink-soft">{failed ? '無法載入，請稍後再試' : '載入中…'}</p>
      </section>
    )
  }

  const next = dungeon.next
  const reset = Math.max(0, dungeon.reset_seconds - secondsSinceUpdate)
  // At midnight the tries are back; the server has the last word.
  const triesLeft = reset === 0 ? dungeon.tries_per_day : dungeon.tries_left
  const expedition = expeditionTries(dungeon.expedition, secondsSinceUpdate)
  const beaten = dungeon.expedition.gold.length
  const mode = choice.mode ?? (next ? 'climb' : 'expedition')
  const floor = mode === 'climb' ? (next?.number ?? null) : beaten > 0 ? Math.min(Math.max(choice.floor ?? beaten, 1), beaten) : null
  const blocked = dungeon.unlimited
    ? null
    : mode === 'climb'
      ? triesLeft === 0
        ? `今天的失敗機會用完了，${formatWait(reset)}後恢復。可以先去加強裝備，或去遠征賺金幣。`
        : null
      : expedition.tries === 0
        ? `遠征次數用完了，${formatWait(expedition.wait)}後恢復 1 次。`
        : null
  const error = fight.isError ? (isOutcomeUnknown(fight.error) ? '無法確認戰鬥結果，請再按一次，不會重複計算' : errorMessage(fight.error)) : null
  const send = () => {
    if (floor === null) return
    fight.mutate(
      { mode, floor, ids: team },
      { onSuccess: (result) => setBattle((b) => ({ id: (b?.id ?? 0) + 1, result })) },
    )
  }

  if (battle) {
    return (
      <BattleView
        key={battle.id}
        result={battle.result}
        blocked={blocked}
        again={floor === null ? null : mode === 'expedition' ? '再遠征一次' : battle.result.won ? `挑戰第 ${floor} 層` : '再試一次'}
        // Until the new state has arrived, `next` is still the floor just fought.
        pending={fight.isPending || (mode === 'climb' && battle.result.won && next?.number === battle.result.floor)}
        error={error}
        onFight={send}
        onClose={() => setBattle(null)}
      />
    )
  }

  return (
    <div className="space-y-5">
      <section className="slab">
        <Heading />
        <Progress dungeon={dungeon} />
        <div role="group" aria-label="選擇戰鬥" className="grid grid-cols-2 gap-2 border-b border-[#dccdaf] p-3 sm:px-4">
          {(['climb', 'expedition'] as const).map((m) => (
            <button
              key={m}
              type="button"
              aria-pressed={m === mode}
              className={`cursor-pointer rounded-sm px-2 py-2 text-center ring-inset ${m === mode ? 'bg-[#f6dfae] ring-2 ring-gold-dark' : 'ring-1 ring-[#dccdaf] hover:bg-slab-dim'}`}
              onClick={() => {
                choose({ mode: m })
                fight.reset() // its error was about the other kind of fight
              }}
            >
              <span className="block font-bold">{m === 'climb' ? '挑戰新樓層' : '遠征賺金幣'}</span>
              {m === 'climb' ? (
                <span className="block text-xs text-ink-soft" data-testid="tries">
                  {dungeon.unlimited ? (
                    '測試模式：次數不限'
                  ) : (
                    <>
                      今日還可失敗 <strong className="text-ink tabular-nums">{triesLeft}</strong> / {dungeon.tries_per_day} 次
                    </>
                  )}
                </span>
              ) : (
                <span className="block text-xs text-ink-soft" data-testid="expeditions">
                  {dungeon.unlimited ? (
                    '測試模式：次數不限'
                  ) : (
                    <>
                      還可出發 <strong className="text-ink tabular-nums">{expedition.tries}</strong> / {dungeon.expedition.max} 次
                    </>
                  )}
                </span>
              )}
            </button>
          ))}
        </div>
        {mode === 'expedition' ? (
          <div className="p-4 sm:p-6" data-testid="expedition">
            {floor === null ? (
              <p className="py-4 text-center text-ink-soft">先通過第 1 層，之後就能反覆遠征賺金幣。</p>
            ) : (
              <div className="flex items-center gap-4">
                <MonsterArt art={`${Math.ceil(floor / FLOORS_PER_REGION)}${floor % FLOORS_PER_REGION === 0 ? '-boss' : ''}`} className="h-28 w-24" />
                <div className="min-w-0 flex-1 space-y-2">
                  <label className="block">
                    <span className="text-sm font-medium">遠征樓層</span>
                    <select className="field mt-1 block w-full max-w-xs px-3 py-2 text-base" value={floor} onChange={(e) => choose({ floor: Number(e.target.value) })}>
                      {Array.from({ length: beaten }, (_, i) => beaten - i).map((n) => (
                        <option key={n} value={n}>
                          第 {n} 層，{REGIONS[Math.ceil(n / FLOORS_PER_REGION) - 1]}
                          {n % FLOORS_PER_REGION === 0 && '首領'}
                        </option>
                      ))}
                    </select>
                  </label>
                  <p>
                    打贏獲得 <strong className="tabular-nums">{formatGold(dungeon.expedition.gold[floor - 1])}</strong> 金幣
                  </p>
                </div>
              </div>
            )}
            <p className="mt-4 text-sm text-ink-soft">
              可以重複打已通關的樓層，樓層越高金幣越多
              {!dungeon.unlimited && `。每 ${formatWait(dungeon.expedition.interval_seconds)}恢復 1 次，最多存 ${dungeon.expedition.max} 次`}
              {expedition.wait > 0 && `；${formatWait(expedition.wait)}後恢復下一次`}。
            </p>
          </div>
        ) : next ? (
          <div className="p-4 sm:p-6" data-testid="next-floor">
            <div className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1">
              <h3 className="font-serif text-2xl">
                第 {next.number} 層{next.boss && <span className="ml-3 rounded-xs bg-pompeii px-2 py-0.5 align-middle font-sans text-sm text-white">首領</span>}
              </h3>
              <p>
                首次通關 <strong className="tabular-nums">{formatGold(next.gold)}</strong> 金幣
              </p>
            </div>
            <ul className={`mt-4 grid gap-3 ${next.monsters.length > 1 ? 'sm:grid-cols-3' : ''}`}>
              {next.monsters.map((m, i) => (
                <li key={i} className="flex items-center gap-3 rounded-sm bg-slab-dim p-2.5 ring-1 ring-[#dccdaf]">
                  <MonsterArt art={m.art} className={next.boss ? 'h-32 w-28' : 'h-20 w-17'} />
                  <div className="min-w-0">
                    <div className={`leading-snug font-medium ${next.boss ? 'text-xl' : ''}`}>{m.name}</div>
                    {next.monsters.length > 1 && <div className="text-xs text-ink-soft">{POSITIONS[i]}</div>}
                    <div className="text-xs text-ink-soft">
                      生命 <strong className="text-ink tabular-nums">{formatGold(m.hp)}</strong>
                    </div>
                    <StatLine stats={m.stats} />
                  </div>
                </li>
              ))}
            </ul>
          </div>
        ) : (
          <p className="px-4 py-8 text-center font-serif text-xl text-laurel">你已打通全部 {dungeon.floors} 層！</p>
        )}
      </section>

      <section className="slab">
        <div className="flex flex-wrap items-baseline justify-between gap-x-4 bg-wine px-4 py-2.5">
          <h2 className="font-serif text-lg text-[#ffe6ae]">出戰隊伍</h2>
          <p className="text-xs text-[#e6c99a]">敵人只打得到最前面的人</p>
        </div>
        {dungeon.starter_available && (
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#dccdaf] bg-[#f6dfae] px-4 py-3">
            <p>第一次來地下城，送你一名見習劍鬥士。</p>
            <button type="button" className="btn px-6 pt-2 pb-2.5" disabled={starter.isPending} onClick={() => starter.mutate()}>
              領取奴隸
            </button>
          </div>
        )}
        {starter.isError && (
          <p role="alert" className="px-4 pt-3 text-sm font-medium text-pompeii">
            {errorMessage(starter.error)}
          </p>
        )}
        {dungeon.slaves.length === 0 ? (
          <p className="px-4 py-8 text-center text-ink-soft">
            你還沒有奴隸。領取上面的新手奴隸，或到
            <button type="button" className="mx-1 cursor-pointer font-medium text-pompeii underline" onClick={() => onShowAuctions('slave')}>
              拍賣場
            </button>
            標下一名。
          </p>
        ) : (
          <>
            {teamError && (
              <p role="alert" className="px-4 pt-3 text-sm font-medium text-pompeii">
                隊伍沒有存到，已改回上次存好的隊伍：{errorMessage(teamError)}
              </p>
            )}
            {gearChange.error && (
              <p role="alert" className="px-4 pt-3 text-sm font-medium text-pompeii">
                剛才更換的裝備沒有存到：{errorMessage(gearChange.error)}
              </p>
            )}
            <Lineup team={team} slaves={dungeon.slaves} onChange={changeTeam} onShowSlave={onShowSlave} />
            {floor !== null && (
              <div className="border-t border-[#dccdaf] px-4 py-4 text-center">
                {error && (
                  <p role="alert" className="mb-3 text-sm font-medium text-pompeii">
                    {error}
                  </p>
                )}
                {blocked && <p className="mb-3 text-sm text-ink-soft">{blocked}</p>}
                <button type="button" className="btn px-10 pt-3 pb-3.5 text-lg" disabled={team.length === 0 || fight.isPending || gearChange.saving || blocked !== null} onClick={send}>
                  {fight.isPending ? '戰鬥中…' : gearChange.saving ? '裝備儲存中…' : mode === 'climb' ? `挑戰第 ${floor} 層` : `遠征第 ${floor} 層`}
                </button>
                <p className="mt-2 text-xs text-ink-soft">{!dungeon.unlimited && (mode === 'climb' ? '輸了只會用掉一次機會，' : '輸贏都會用掉一次遠征，')}奴隸和裝備不會損失</p>
              </div>
            )}
            <Bench team={team} slaves={dungeon.slaves} onToggle={(id) => changeTeam(toggleMember(team, id))} />
          </>
        )}
      </section>
    </div>
  )
}

function Heading({ children }: { children?: React.ReactNode }) {
  return (
    <div className="flex flex-wrap items-baseline justify-between gap-x-4 bg-wine px-4 py-2.5">
      <h2 className="font-serif text-lg text-[#ffe6ae]">地下城</h2>
      <p className="text-sm text-[#e6c99a]">{children}</p>
    </div>
  )
}

/** The six regions, and the ten floors of the current one. */
function Progress({ dungeon }: { dungeon: Dungeon }) {
  const current = Math.min(REGIONS.length - 1, Math.floor(dungeon.floor / FLOORS_PER_REGION))
  const beaten = dungeon.floor - current * FLOORS_PER_REGION
  return (
    <div className="border-b border-[#dccdaf] px-4 py-3">
      <ol className="grid grid-cols-3 gap-1.5 text-center text-sm sm:grid-cols-6">
        {REGIONS.map((name, i) => (
          <li
            key={name}
            aria-current={i === current ? 'step' : undefined}
            className={`rounded-xs px-1 py-1 ${i < current ? 'bg-laurel text-white' : i === current ? 'bg-gold font-bold ring-1 ring-gold-dark' : 'bg-slab-dim text-ink-soft'}`}
          >
            {name}
            <span className="block text-xs font-normal tabular-nums">
              {i * FLOORS_PER_REGION + 1}–{(i + 1) * FLOORS_PER_REGION} 層
            </span>
          </li>
        ))}
      </ol>
      <div className="mt-2.5 flex gap-1" role="img" aria-label={`${REGIONS[current]}已通過 ${beaten} / ${FLOORS_PER_REGION} 層`}>
        {Array.from({ length: FLOORS_PER_REGION }, (_, i) => (
          <span key={i} className={`h-2 rounded-xs ${i === FLOORS_PER_REGION - 1 ? 'flex-[2]' : 'flex-1'} ${i < beaten ? 'bg-laurel' : i === beaten ? 'bg-gold-dark' : 'bg-[#d3c3a2]'}`} />
        ))}
      </div>
    </div>
  )
}

interface LineupProps {
  team: number[]
  slaves: DungeonSlave[]
  onChange: (team: number[]) => void
  onShowSlave: (id: number) => void
}

function Lineup({ team, slaves, onChange, onShowSlave }: LineupProps) {
  return (
    <ol className="grid gap-3 p-4 md:grid-cols-3" data-testid="lineup">
      {POSITIONS.map((position, i) => {
        const s = slaves.find((x) => x.id === team[i])
        if (!s) {
          return (
            <li key={position} className="grid min-h-20 place-items-center rounded-sm border-2 border-dashed border-edge p-3 text-sm text-ink-soft">
              {position}：從下方選一名奴隸
            </li>
          )
        }
        return (
          <li key={position} className="flex flex-col rounded-sm p-3 ring-1 ring-edge">
            <div className="flex gap-3">
              <ItemArt item={{ name: s.name, type: 'slave' }} className="h-24 w-20" />
              <div className="min-w-0 flex-1">
                <div className="text-xs font-bold text-pompeii">{position}</div>
                <div className="font-serif leading-snug">{s.name}</div>
                <div className="text-xs text-ink-soft">
                  {s.level} 級，生命 <strong className="text-ink tabular-nums">{formatGold(s.hp)}</strong>
                </div>
                <StatLine stats={s.stats} />
                <div className="mt-0.5 text-xs text-ember">{KIND_RULES[s.kind].rule}</div>
              </div>
            </div>
            <div className="mt-auto flex gap-2 pt-2.5 text-sm">
              {i > 0 && (
                <button type="button" className="btn-plain flex-1 py-1.5" aria-label={`${s.name}往前移`} onClick={() => onChange(moveForward(team, i))}>
                  往前移
                </button>
              )}
              <button type="button" className="btn-plain flex-1 py-1.5" aria-label={`${s.name}的裝備`} onClick={() => onShowSlave(s.id)}>
                裝備
              </button>
              {team.length > 1 && (
                <button type="button" className="btn-plain flex-1 py-1.5" aria-label={`${s.name}離隊`} onClick={() => onChange(toggleMember(team, s.id))}>
                  離隊
                </button>
              )}
            </div>
          </li>
        )
      })}
    </ol>
  )
}

/** The slaves that stay behind. */
function Bench({ team, slaves, onToggle }: { team: number[]; slaves: DungeonSlave[]; onToggle: (id: number) => void }) {
  const rest = slaves.filter((s) => !team.includes(s.id))
  if (rest.length === 0) return null
  const full = team.length >= TEAM_SIZE
  return (
    <div className="border-t border-[#dccdaf] p-4">
      <h3 className="mb-2 text-sm font-bold text-ink-soft">{full ? '其他奴隸（隊伍已滿，先讓一名離隊）' : '點選奴隸加入隊伍'}</h3>
      <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3" data-testid="bench">
        {rest.map((s) => (
          <li key={s.id}>
            <button
              type="button"
              disabled={full}
              className="flex w-full cursor-pointer items-center gap-3 rounded-sm p-2 text-left ring-1 ring-[#dccdaf] ring-inset hover:bg-slab-dim disabled:cursor-not-allowed disabled:opacity-55 disabled:hover:bg-transparent"
              onClick={() => onToggle(s.id)}
            >
              <ItemArt item={{ name: s.name, type: 'slave' }} className="h-14 w-12" />
              <span className="min-w-0">
                <span className="block font-serif leading-snug">
                  {s.name} <span className="font-sans text-xs text-ink-soft">{s.level} 級</span>
                </span>
                <span className="block text-xs text-ink-soft">
                  生命 <strong className="text-ink tabular-nums">{formatGold(s.hp)}</strong>
                </span>
                <StatLine stats={s.stats} />
              </span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}
