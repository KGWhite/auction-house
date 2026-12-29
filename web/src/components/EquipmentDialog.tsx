import { useEffect, useRef } from 'react'
import { itemTypeLabel } from '../labels'
import type { Roster, Slave } from '../types'
import { ItemArt } from './ItemArt'
import { StatChange, StatLine } from './StatLine'

interface Props {
  slot: string
  slave: Slave
  roster: Roster
  pending: boolean
  error: string | null
  onWear: (itemId: number, slaveId: number | null) => void
  onShowAuctions: (type: string) => void
  onClose: () => void
}

/** Chooses what the slave wears in one slot. */
export function EquipmentDialog({ slot, slave, roster, pending, error, onWear, onShowAuctions, onClose }: Props) {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = dialog.current
    d?.showModal()
    return () => d?.close()
  }, [])

  const label = itemTypeLabel(slot)
  const all = roster.equipment.filter((e) => e.type === slot)
  const worn = all.find((e) => e.slave_id === slave.id)
  // What is worn comes first, then what nobody needs.
  const rank = (id: number | null) => (id === slave.id ? 0 : id === null ? 1 : 2)
  const items = all.toSorted((a, b) => rank(a.slave_id) - rank(b.slave_id))

  return (
    <dialog
      ref={dialog}
      aria-labelledby="equipment-dialog-title"
      className="slab m-auto w-[calc(100%-1.5rem)] max-w-lg p-0 text-ink backdrop:bg-[#1c0a10]/65"
      onCancel={(e) => {
        e.preventDefault() // unmounting closes it
        onClose()
      }}
      onClick={(e) => e.target === dialog.current && onClose()}
    >
      <div className="flex max-h-[80dvh] flex-col">
        <div className="flex items-start justify-between gap-4 border-b border-[#dccdaf] px-4 py-3">
          <div>
            <h2 id="equipment-dialog-title" className="text-xl font-bold">
              {label}
            </h2>
            <p className="text-sm text-ink-soft">
              {slave.name}（{slave.level} 級）
            </p>
          </div>
          <button type="button" aria-label="關閉" className="-m-1 cursor-pointer p-2 text-2xl leading-none" onClick={onClose}>
            ×
          </button>
        </div>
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
                        {other.name}（{other.level} 級）正在使用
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
      </div>
    </dialog>
  )
}
