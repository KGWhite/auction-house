import { ITEM_TYPES } from './labels'

/** The items of internal/item/templates.go, worst to best; the art files are named <type>-<tier>.svg. */
export const ITEM_NAMES: Record<string, readonly string[]> = {
  weapon: ['鏽蝕短劍', '精鋼長劍', '騎士戰刃', '屠龍巨劍'],
  shield: ['木製圓盾', '鐵製塔盾', '守衛之盾', '聖光壁壘'],
  armor: ['粗皮甲', '鎖子甲', '板甲', '龍鱗鎧'],
  helmet: ['皮帽', '鐵盔', '騎士頭盔', '王者皇冠'],
  gloves: ['布手套', '皮手套', '鋼鐵護手', '巨人之握'],
  boots: ['草鞋', '皮靴', '鐵靴', '疾風戰靴'],
  ring: ['銅戒指', '銀戒指', '黃金戒指', '蒼穹之戒'],
  amulet: ['骨製護符', '銀製護符', '秘法護符', '永恆聖物'],
}

/** The slaves of templates.go in the same order; the art files are named <kind>-<tier>.svg. */
export const SLAVE_NAMES: Record<string, readonly string[]> = {
  blade: ['見習劍鬥士', '雙劍鬥士', '赤焰劍豪', '不敗劍王'],
  guard: ['見習盾鬥士', '重盾鬥士', '鐵壁衛士', '鋼鐵巨像'],
  net: ['見習網鬥士', '三叉戟士', '疾影獵手', '海神之戟'],
}

/** The scenes of internal/dungeon/floors.go, ten floors each; the art files are named <number>.svg and <number>-boss.svg. */
export const REGIONS = ['地下獸欄', '廢棄水道', '骸骨墓道', '熔火鍛坊', '迷宮深處', '冥府之門'] as const

const monsterFiles = import.meta.glob<string>('./assets/monsters/*.svg', { eager: true, import: 'default', query: '?url' })

export function monsterArt(art: string): string | undefined {
  return monsterFiles[`./assets/monsters/${art}.svg`]
}

const slaveFiles = import.meta.glob<string>('./assets/slaves/*.svg', { eager: true, import: 'default', query: '?url' })
const files = import.meta.glob<string>('./assets/items/*.svg', { eager: true, import: 'default', query: '?url' })

/** The picture for an item and its quality tier (1–4). An unknown item gets the plainest picture of its type. */
export function itemArt(item: { name: string; type: string }): { src: string | undefined; tier: number } {
  if (item.type === 'slave') {
    const kind = Object.keys(SLAVE_NAMES).find((k) => SLAVE_NAMES[k].includes(item.name)) ?? 'blade'
    const tier = Math.max(0, SLAVE_NAMES[kind].indexOf(item.name)) + 1
    return { src: slaveFiles[`./assets/slaves/${kind}-${tier}.svg`], tier }
  }
  const tier = Math.max(0, ITEM_NAMES[item.type]?.indexOf(item.name) ?? 0) + 1
  const type = ITEM_TYPES.includes(item.type) ? item.type : 'armor'
  return { src: files[`./assets/items/${type}-${tier}.svg`], tier }
}
