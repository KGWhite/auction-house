import { compareWith } from '../compare'
import { itemTypeLabel } from '../labels'
import type { Item, Roster, Slave } from '../types'
import { Dialog } from './Dialog'
import { ItemArt } from './ItemArt'
import { StatChange, StatLine } from './StatLine'

/** Chooses the slave that every auction in the list is compared with. */
export function ComparePicker({ slaves, selected, onSelect }: { slaves: Slave[]; selected: Slave; onSelect: (id: number) => void }) {
  return (
    <label className="flex items-center gap-2 border-b border-[#dccdaf] px-4 py-2.5 text-sm">
      <span className="shrink-0 font-medium text-ink-soft">比較對象</span>
      <select className="field min-w-0 flex-1 px-2 py-2 sm:flex-none sm:py-1.5" value={selected.id} onChange={(e) => onSelect(Number(e.target.value))}>
        {slaves.map((s) => (
          <option key={s.id} value={s.id}>
            {s.name} {s.level} 級（攻 {s.total.attack} 防 {s.total.defense} 敏 {s.total.agility}）
          </option>
        ))}
      </select>
    </label>
  )
}

interface LineProps {
  item: Item
  slave: Slave
  roster: Roster
  onOpen: () => void
}

/** What the slave has now and what the auctioned item would change; opens the comparison with all slaves. */
export function CompareLine({ item, slave, roster, onOpen }: LineProps) {
  const { worn, current } = compareWith(item, slave, roster)
  return (
    <button
      type="button"
      className="mt-1.5 block cursor-pointer rounded-xs border-l-2 border-gold-dark bg-slab-dim/70 px-2 py-1 text-left text-xs hover:bg-slab-dim"
      aria-haspopup="dialog"
      data-testid="compare"
      onClick={onOpen}
    >
      <span className="block text-ink-soft">
        {item.type === 'slave' ? `比${slave.name}本身` : worn ? `${slave.name}穿著 ${worn.name} ${worn.level} 級` : `${slave.name}的${itemTypeLabel(item.type)}欄空著`}
      </span>
      <span className="flex items-end justify-between gap-3">
        <StatChange current={current} next={item.stats} />
        <span className="shrink-0 font-medium text-pompeii underline">詳細</span>
      </span>
    </button>
  )
}

/** The auctioned item against every slave, and against what lies unused. */
export function CompareDialog({ item, roster, onClose }: { item: Item; roster: Roster; onClose: () => void }) {
  const label = itemTypeLabel(item.type)
  const spare = roster.equipment.filter((e) => e.type === item.type && e.slave_id === null)
  return (
    <Dialog
      title={`${item.name}（${item.level} 級）`}
      subtitle={
        <>
          <StatLine stats={item.stats} />
          <p className="mt-1">{item.type === 'slave' ? '和你的奴隸相比，不計裝備' : '換上後，每名奴隸的增減'}</p>
        </>
      }
      onClose={onClose}
    >
      <div className="overflow-y-auto">
        <ul className="divide-y divide-[#dccdaf]" data-testid="compare-slaves">
          {roster.slaves.map((s) => {
            const { worn, current } = compareWith(item, s, roster)
            return (
              <li key={s.id} className="flex items-center gap-3 px-4 py-3">
                <ItemArt item={{ name: s.name, type: 'slave' }} className="h-16 w-14" />
                <div className="min-w-0 flex-1">
                  <div className="font-serif leading-snug">
                    {s.name} <span className="font-sans text-xs text-ink-soft">{s.level} 級</span>
                  </div>
                  {item.type === 'slave' ? (
                    <StatLine stats={s.base} />
                  ) : worn ? (
                    <div className="flex flex-wrap gap-x-2.5 text-xs">
                      <span>
                        穿著 {worn.name} {worn.level} 級
                      </span>
                      <StatLine stats={worn.stats} />
                    </div>
                  ) : (
                    <div className="text-xs text-ink-soft">{label}欄空著</div>
                  )}
                  <StatChange current={current} next={item.stats} />
                </div>
                {worn && <ItemArt item={worn} className="h-14 w-12" />}
              </li>
            )
          })}
        </ul>
        {spare.length > 0 && (
          <>
            <h3 className="border-y border-[#dccdaf] bg-slab-dim px-4 py-1.5 text-sm font-bold text-ink-soft">你還有沒人穿的{label}</h3>
            <ul className="divide-y divide-[#dccdaf]" data-testid="compare-spare">
              {spare.map((e) => (
                <li key={e.id} className="flex items-center gap-3 px-4 py-3">
                  <ItemArt item={e} className="h-14 w-12" />
                  <div>
                    <div className="font-serif leading-snug">
                      {e.name} <span className="font-sans text-xs text-ink-soft">{e.level} 級</span>
                    </div>
                    <StatLine stats={e.stats} />
                    <div className="flex gap-x-1.5 text-xs">
                      <span className="text-ink-soft">拍賣這件比它</span>
                      <StatChange current={e.stats} next={item.stats} />
                    </div>
                  </div>
                </li>
              ))}
            </ul>
          </>
        )}
      </div>
    </Dialog>
  )
}
