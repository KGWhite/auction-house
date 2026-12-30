import { describe, expect, it } from 'vitest'
import { sellWarnings } from './sell'
import type { Roster } from './types'

const stats = { attack: 1, defense: 1, agility: 1 }
const slave = (id: number) => ({ id, name: `奴隸${id}`, level: 1, base: stats, total: stats, sell_price: 10 })
const boots = (id: number, slaveId: number | null) => ({ id, name: '草鞋', type: 'boots', level: 1, stats, slave_id: slaveId, sell_price: 10 })

describe('warnings before selling a slave', () => {
  const roster: Roster = { slaves: [slave(1), slave(2)], equipment: [boots(3, 1), boots(4, 2), boots(5, null)] }

  it('says nothing about a slave that nobody will miss', () => {
    expect(sellWarnings(1, { ...roster, equipment: [boots(4, 2)] }, [2], false)).toEqual([])
  })
  it('mentions the equipment and the team', () => {
    const w = sellWarnings(1, roster, [2, 1], false)
    expect(w).toHaveLength(2)
    expect(w[0]).toContain('1 件裝備')
    expect(w[1]).toContain('隊伍')
    expect(sellWarnings(1, roster, undefined, false)).toHaveLength(1)
  })
  it('tells when the whole team goes', () => {
    expect(sellWarnings(2, { ...roster, equipment: [] }, [2], false)).toEqual([expect.stringContaining('自動選')])
  })
  it('mentions the only slave, and the free one while it can be taken', () => {
    const only = { slaves: [slave(1)], equipment: [] }
    expect(sellWarnings(1, only, [1], true)[0]).toContain('領取免費')
    expect(sellWarnings(1, only, [], false)[0]).not.toContain('領取免費')
  })
})
