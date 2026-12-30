import type { Equipment, Item, Roster, Slave, Stats } from './types'

/** The slave that the player looks at, or else the first one. */
export function pickSlave(roster: Roster | undefined, id: number | null): Slave | undefined {
  return roster?.slaves.find((s) => s.id === id) ?? roster?.slaves[0]
}

export interface Comparison {
  /** What the slave wears in the slot of the item; undefined when the slot is empty or the item is a slave. */
  worn: Equipment | undefined
  /** What the item's stats are measured against; undefined when it would fill an empty slot. */
  current: Stats | undefined
}

/**
 * Equipment is compared with what the slave wears in the same slot. A slave is
 * compared by its own stats, because the equipment can move to the new one.
 */
export function compareWith(item: Item, slave: Slave, roster: Roster): Comparison {
  if (item.type === 'slave') return { worn: undefined, current: slave.base }
  const worn = roster.equipment.find((e) => e.slave_id === slave.id && e.type === item.type)
  return { worn, current: worn?.stats }
}
