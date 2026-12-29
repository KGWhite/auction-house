import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { ITEM_NAMES, REGIONS, SLAVE_NAMES, itemArt, monsterArt } from './art'
import { ITEM_TYPES } from './labels'

describe('item art', () => {
  it('has a different picture for each of the 32 items', () => {
    const all = Object.entries(ITEM_NAMES).flatMap(([type, names]) => names.map((name) => itemArt({ name, type })))
    expect(Object.keys(ITEM_NAMES)).toEqual(ITEM_TYPES)
    expect(all.every((a) => a.src)).toBe(true)
    expect(new Set(all.map((a) => a.src)).size).toBe(32)
    expect(itemArt({ name: '屠龍巨劍', type: 'weapon' }).tier).toBe(4)
  })

  it('has a different picture for each of the 12 slaves', () => {
    const all = Object.values(SLAVE_NAMES).flat().map((name) => itemArt({ name, type: 'slave' }))
    expect(all.every((a) => a.src)).toBe(true)
    expect(new Set(all.map((a) => a.src)).size).toBe(12)
    expect(itemArt({ name: '海神之戟', type: 'slave' }).tier).toBe(4)
    expect(itemArt({ name: '新的鬥士', type: 'slave' }).src).toBeTruthy()
  })

  it('has a monster and a boss for each region of the dungeon', () => {
    const all = REGIONS.flatMap((_, i) => [monsterArt(`${i + 1}`), monsterArt(`${i + 1}-boss`)])
    expect(all.every(Boolean)).toBe(true)
    expect(new Set(all).size).toBe(12)
  })

  it('falls back for items it does not know', () => {
    expect(itemArt({ name: '新的劍', type: 'weapon' })).toEqual(itemArt({ name: '鏽蝕短劍', type: 'weapon' }))
    expect(itemArt({ name: '長矛', type: 'spear' }).src).toBeTruthy()
  })

  it('can write every item name in the heading font', () => {
    const glyphs = readFileSync(new URL('./assets/fonts/glyphs.txt', import.meta.url), 'utf8')
    const missing = [...Object.values(ITEM_NAMES).concat(Object.values(SLAVE_NAMES)).flat().join('')].filter((c) => !glyphs.includes(c))
    expect(missing).toEqual([])
  })
})
