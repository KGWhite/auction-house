import { POSITIONS } from '../dungeon'
import { itemTypeLabel } from '../labels'
import type { Roster, Slave } from '../types'
import { Dialog } from './Dialog'
import { ItemArt } from './ItemArt'
import { StatChange, StatLine } from './StatLine'

interface Props {
  slot: string
  slave: Slave
  roster: Roster
  team: number[] | undefined
  pending: boolean
  error: string | null
  onWear: (itemId: number, slaveId: number | null) => void
  onShowAuctions: (type: string) => void
  onClose: () => void
}

/** Chooses what the slave wears in one slot. */
export function EquipmentDialog({ slot, slave, roster, team, pending, error, onWear, onShowAuctions, onClose }: Props) {
  const label = itemTypeLabel(slot)
  const all = roster.equipment.filter((e) => e.type === slot)
  const worn = all.find((e) => e.slave_id === slave.id)
  // What is worn comes first, then what nobody needs.
  const rank = (id: number | null) => (id === slave.id ? 0 : id === null ? 1 : 2)
  const items = all.toSorted((a, b) => rank(a.slave_id) - rank(b.slave_id))

  const describe = (s: Slave) => `${s.name}（${s.level} 級${team?.includes(s.id) ? `，隊伍${POSITIONS[team.indexOf(s.id)]}` : ''}）`

  return (
    <Dialog title={label} subtitle={describe(slave)} onClose={onClose}>
      {error && (
        <p role="alert" className="px-4 pt-3 text-sm font-medium text-pompeii">
          {error}
        </p>
      )}
      {items.length === 0 ? (
        <div className="space-y-4 px-4 py-8 text-center text-ink-soft">
          <p>你還沒有{label}。</p>
          <button type="button" className="btn px-6 pt-2 pb-2.5" onClick={() => onShowAuctions(slot)}>
            到拍賣場找{label}
          </button>
        </div>
      ) : (
        <ul className="divide-y divide-[#dccdaf] overflow-y-auto">
          {items.map((e) => {
            const other = e.slave_id !== slave.id ? roster.slaves.find((s) => s.id === e.slave_id) : undefined
            return (
              <li key={e.id} className={`flex items-center gap-3 px-4 py-3 ${e === worn ? 'bg-[#e3ead3]' : ''}`}>
                <ItemArt item={e} className="h-16 w-14" />
                <div className="min-w-0 flex-1">
                  <div className="font-serif leading-snug">
                    {e.name} <span className="font-sans text-xs text-ink-soft">{e.level} 級</span>
                  </div>
                  <StatLine stats={e.stats} />
                  {e === worn ? <div className="text-xs font-bold text-laurel">穿戴中</div> : worn && <StatChange current={worn.stats} next={e.stats} />}
                  {other && (
                    <div className="text-xs text-ember">
                      {describe(other)}正在使用
                    </div>
                  )}
                </div>
                <button
                  type="button"
                  disabled={pending}
                  className={`${e === worn ? 'btn-plain py-2' : 'btn pt-2 pb-2.5'} min-w-20 shrink-0 px-4 disabled:opacity-60`}
                  onClick={() => onWear(e.id, e === worn ? null : slave.id)}
                >
                  {e === worn ? '卸下' : other ? '換過來' : '穿上'}
                </button>
              </li>
            )
          })}
        </ul>
      )}
    </Dialog>
  )
}
