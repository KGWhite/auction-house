import { useState, type ReactNode } from 'react'
import { api } from '../api'
import { useChangeGear, useTeam } from '../changes'
import { pickSlave } from '../compare'
import { POSITIONS } from '../dungeon'
import { formatGold } from '../format'
import { ITEM_TYPES, STAT_KEYS, STAT_LABELS, errorMessage, itemTypeLabel } from '../labels'
import type { Dungeon, Equipment, Roster, Slave, Viewer } from '../types'
import { EquipmentDialog } from './EquipmentDialog'
import { ItemArt } from './ItemArt'
import { SellDialog } from './SellDialog'

interface Props {
  viewer: Viewer
  roster: Roster | undefined
  dungeon: Dungeon | undefined
  failed: boolean
  selectedId: number | null
  onSelect: (id: number) => void
  onShowAuctions: (type: string) => void
  onSold: (name: string, gold: number) => void
}

export function SlavesPanel({ viewer, roster, dungeon, failed, selectedId, onSelect, onShowAuctions, onSold }: Props) {
  const { team } = useTeam(viewer, dungeon)
  const [slot, setSlot] = useState<string | null>(null)
  const [selling, setSelling] = useState<Slave | null>(null)
  const close = () => setSlot(null)
  const wear = useChangeGear(viewer, ({ itemId, slaveId }: { itemId: number; slaveId: number | null }) => api.wear(viewer, itemId, slaveId), close)
  const takeOffAll = useChangeGear(viewer, (slaveId: number) => api.takeOffAll(viewer, slaveId), close)

  const openSlot = (type: string) => {
    wear.reset() // forget the previous error
    setSlot(type)
  }

  const slave = pickSlave(roster, selectedId)

  return (
    <section className="slab">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 bg-wine px-4 py-2.5">
        <h2 className="font-serif text-lg text-[#ffe6ae]">我的奴隸</h2>
        <p className="text-xs text-[#e6c99a]">點選裝備欄，換上你得標的裝備</p>
      </div>
      {!roster ? (
        <p className="px-4 py-10 text-center text-sm text-ink-soft">{failed ? '無法載入，請稍後再試' : '載入中…'}</p>
      ) : !slave ? (
        <div className="space-y-4 px-4 py-10 text-center text-ink-soft">
          <p>你還沒有奴隸。標下一名奴隸，就能為他穿上得標的裝備。</p>
          <button type="button" className="btn px-6 pt-2 pb-2.5" onClick={() => onShowAuctions('slave')}>
            查看奴隸拍賣
          </button>
        </div>
      ) : (
        <div className="lg:grid lg:grid-cols-[17rem_1fr]">
          <SlaveList slaves={roster.slaves} team={team} selected={slave} onSelect={onSelect} />
          <SlaveSheet slave={slave} team={team} equipment={roster.equipment} onOpen={openSlot}>
            {wear.isError && !slot && (
              <p role="alert" className="mt-4 text-center text-sm font-medium text-pompeii">
                剛才更換的裝備沒有存到：{errorMessage(wear.error)}
              </p>
            )}
            <TakeOffAll
              key={slave.id}
              count={roster.equipment.filter((e) => e.slave_id === slave.id).length}
              pending={takeOffAll.isPending}
              error={takeOffAll.isError && takeOffAll.variables === slave.id ? errorMessage(takeOffAll.error) : null}
              onConfirm={() => takeOffAll.mutate(slave.id)}
            />
            <div className="mt-3 text-center text-sm text-ink-soft">
              {slave.sell_price === null ? (
                '這名奴隸不能賣出'
              ) : (
                <button type="button" className="cursor-pointer px-3 py-2 font-medium text-pompeii underline" onClick={() => setSelling(slave)}>
                  賣出這名奴隸（{formatGold(slave.sell_price)} 金幣）
                </button>
              )}
            </div>
          </SlaveSheet>
        </div>
      )}
      {selling && selling.sell_price !== null && roster && (
        <SellDialog
          viewer={viewer}
          item={{ id: selling.id, name: selling.name, type: 'slave', level: selling.level, stats: selling.base }}
          price={selling.sell_price}
          roster={roster}
          onSold={onSold}
          onClose={() => setSelling(null)}
        />
      )}
      {slot && slave && roster && (
        <EquipmentDialog
          slot={slot}
          slave={slave}
          roster={roster}
          team={team}
          pending={wear.isPending}
          error={wear.isError ? errorMessage(wear.error) : null}
          onWear={(itemId, slaveId) => wear.mutate({ itemId, slaveId })}
          onShowAuctions={onShowAuctions}
          onClose={close}
        />
      )}
    </section>
  )
}

/** A row to swipe through on phones, a column next to the sheet on wide screens. */
function SlaveList({ slaves, team, selected, onSelect }: { slaves: Slave[]; team: number[] | undefined; selected: Slave; onSelect: (id: number) => void }) {
  return (
    <ul className="flex gap-2 overflow-x-auto border-b border-[#dccdaf] p-3 lg:max-h-[40rem] lg:flex-col lg:overflow-y-auto lg:border-r lg:border-b-0" data-testid="slave-list">
      {slaves.map((s) => (
        <li key={s.id} className="shrink-0">
          <button
            type="button"
            aria-pressed={s.id === selected.id}
            className={`flex w-full cursor-pointer items-center gap-3 rounded-sm p-2 pr-4 text-left ring-inset ${
              s.id === selected.id ? 'bg-[#f6dfae] ring-2 ring-gold-dark' : 'ring-1 ring-[#dccdaf] hover:bg-slab-dim'
            }`}
            onClick={() => onSelect(s.id)}
          >
            <ItemArt item={{ name: s.name, type: 'slave' }} className="h-14 w-12" />
            <span>
              <span className="block font-serif leading-snug whitespace-nowrap">{s.name}</span>
              <span className="block text-xs text-ink-soft">
                {s.level} 級
                {team?.includes(s.id) && <span className="ml-1.5 rounded-xs bg-pompeii px-1.5 py-0.5 text-white">隊伍{POSITIONS[team.indexOf(s.id)]}</span>}
              </span>
            </span>
          </button>
        </li>
      ))}
    </ul>
  )
}

interface SheetProps {
  slave: Slave
  team: number[] | undefined
  equipment: Equipment[]
  onOpen: (slot: string) => void
  children: ReactNode
}

function SlaveSheet({ slave, team, equipment, onOpen, children }: SheetProps) {
  const slots = (types: string[]) => (
    <div className="flex flex-col justify-between gap-3">
      {types.map((t) => (
        <Slot
          key={t}
          type={t}
          worn={equipment.find((e) => e.slave_id === slave.id && e.type === t)}
          spare={equipment.filter((e) => e.type === t && e.slave_id === null).length}
          onOpen={() => onOpen(t)}
        />
      ))}
    </div>
  )
  return (
    <div className="p-4 sm:p-6" data-testid="slave-sheet">
      <div className="text-center">
        <h3 className="font-serif text-2xl">{slave.name}</h3>
        <p className="text-sm text-ink-soft">{slave.level} 級奴隸</p>
        {team && (
          <p className="mt-1 text-sm" data-testid="team-status">
            {team.includes(slave.id) ? (
              <strong className="text-pompeii">出戰隊伍的{POSITIONS[team.indexOf(slave.id)]}，地下城和遠征都會上場</strong>
            ) : (
              <span className="text-ink-soft">不在出戰隊伍中</span>
            )}
          </p>
        )}
      </div>
      <div className="mx-auto mt-4 grid max-w-lg grid-cols-[4.75rem_1fr_4.75rem] gap-3 sm:grid-cols-[6rem_1fr_6rem] sm:gap-5">
        {slots(ITEM_TYPES.slice(0, 4))}
        <div className="flex flex-col gap-3">
          <ItemArt item={{ name: slave.name, type: 'slave' }} className="min-h-56 flex-1" />
          <dl className="space-y-1.5" data-testid="slave-stats">
            {STAT_KEYS.map((k) => (
              <div key={k} className="flex items-center justify-between gap-2 rounded-sm bg-slab-dim px-3 py-1 ring-1 ring-[#dccdaf]">
                <dt className="text-sm text-ink-soft">{STAT_LABELS[k]}</dt>
                <dd className="text-right leading-tight tabular-nums">
                  <span className="block text-xl leading-tight font-bold">{formatGold(slave.total[k])}</span>
                  <span className="block text-xs text-ink-soft">
                    本身 {formatGold(slave.base[k])}
                    <span className="font-bold text-laurel"> +{formatGold(slave.total[k] - slave.base[k])}</span>
                  </span>
                </dd>
              </div>
            ))}
          </dl>
        </div>
        {slots(ITEM_TYPES.slice(4))}
      </div>
      {children}
    </div>
  )
}

/** Asks once more, because putting everything back on takes a tap or two per item. */
function TakeOffAll({ count, pending, error, onConfirm }: { count: number; pending: boolean; error: string | null; onConfirm: () => void }) {
  const [asking, setAsking] = useState(false)
  return (
    <div className="mx-auto mt-5 max-w-lg text-center">
      {error && (
        <p role="alert" className="mb-2 text-sm font-medium text-pompeii">
          {error}
        </p>
      )}
      {asking && count > 0 ? (
        <div className="flex flex-wrap items-center justify-center gap-3">
          <p className="w-full sm:w-auto">確定卸下身上 {count} 件裝備？</p>
          <button
            type="button"
            className="btn px-6 pt-2 pb-2.5"
            disabled={pending}
            onClick={() => {
              setAsking(false)
              onConfirm()
            }}
          >
            全部卸下
          </button>
          <button type="button" className="btn-plain px-6 py-2" onClick={() => setAsking(false)}>
            取消
          </button>
        </div>
      ) : (
        <button type="button" className="btn-plain px-6 py-2 disabled:cursor-not-allowed disabled:opacity-60" disabled={count === 0 || pending} onClick={() => setAsking(true)}>
          {pending ? '處理中…' : count === 0 ? '身上沒有裝備' : `卸下全部裝備（${count} 件）`}
        </button>
      )}
    </div>
  )
}

function Slot({ type, worn, spare, onOpen }: { type: string; worn: Equipment | undefined; spare: number; onOpen: () => void }) {
  const label = itemTypeLabel(type)
  return (
    <button
      type="button"
      className="group cursor-pointer text-center"
      aria-label={worn ? `${label}：${worn.name} ${worn.level} 級，更換` : `${label}：空的，${spare} 件可穿`}
      onClick={onOpen}
    >
      {worn ? (
        <ItemArt item={worn} className="mx-auto h-16 w-14 group-hover:brightness-125" />
      ) : (
        <span
          className={`mx-auto grid h-16 w-14 place-items-center rounded-t-full rounded-b-xs border-2 border-dashed text-2xl leading-none group-hover:bg-slab-dim ${
            spare > 0 ? 'border-laurel text-laurel' : 'border-edge text-edge'
          }`}
          aria-hidden="true"
        >
          +
        </span>
      )}
      <span className="mt-1 block text-xs leading-tight font-medium">{worn ? worn.name : label}</span>
      <span className={`block text-xs leading-tight ${!worn && spare > 0 ? 'font-bold text-laurel' : 'text-ink-soft'}`}>
        {worn ? `${worn.level} 級` : spare > 0 ? `${spare} 件可穿` : '空的'}
      </span>
    </button>
  )
}
