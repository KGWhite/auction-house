import { describe, expect, it } from 'vitest'
import { compareWith, pickSlave } from './compare'
import type { Item, Roster, Stats } from './types'

const stats = (attack: number, defense = 0, agility = 0): Stats => ({ attack, defense, agility })
const roster: Roster = {
  slaves: [
    { id: 1, name: '重盾鬥士', level: 20, base: stats(50, 120, 50), total: stats(150, 120, 50), sell_price: null },
    { id: 2, name: '見習劍鬥士', level: 1, base: stats(60, 30, 40), total: stats(60, 30, 40), sell_price: null },
  ],
  equipment: [
    { id: 10, name: '短劍', type: 'weapon', level: 9, stats: stats(80), slave_id: null, sell_price: null },
    { id: 11, name: '長劍', type: 'weapon', level: 15, stats: stats(100), slave_id: 1, sell_price: null },
  ],
}
const sword: Item = { name: '戰斧', type: 'weapon', level: 18, stats: stats(130) }

describe('comparing an auction with what the player has', () => {
  it('uses the chosen slave, or the first when it is gone', () => {
    expect(pickSlave(roster, 2)?.id).toBe(2)
    expect(pickSlave(roster, 99)?.id).toBe(1)
    expect(pickSlave(roster, null)?.id).toBe(1)
    expect(pickSlave({ slaves: [], equipment: [] }, 1)).toBeUndefined()
    expect(pickSlave(undefined, 1)).toBeUndefined()
  })
  it('compares equipment with the same slot of that slave only', () => {
    expect(compareWith(sword, roster.slaves[0], roster)).toEqual({ worn: roster.equipment[1], current: stats(100) })
    expect(compareWith(sword, roster.slaves[1], roster)).toEqual({ worn: undefined, current: undefined })
    expect(compareWith({ ...sword, type: 'ring' }, roster.slaves[0], roster).worn).toBeUndefined()
  })
  it('compares slaves without their equipment', () => {
    const slave: Item = { name: '雙劍鬥士', type: 'slave', level: 15, stats: stats(105, 50, 70) }
    expect(compareWith(slave, roster.slaves[0], roster)).toEqual({ worn: undefined, current: stats(50, 120, 50) })
  })
})
