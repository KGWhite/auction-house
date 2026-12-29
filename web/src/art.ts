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

const files = import.meta.glob<string>('./assets/items/*.svg', { eager: true, import: 'default', query: '?url' })

/** The picture for an item and its quality tier (1–4). An unknown item gets the plainest picture of its type. */
export function itemArt(item: { name: string; type: string }): { src: string | undefined; tier: number } {
  const tier = Math.max(0, ITEM_NAMES[item.type]?.indexOf(item.name) ?? 0) + 1
  const type = ITEM_TYPES.includes(item.type) ? item.type : 'armor'
  return { src: files[`./assets/items/${type}-${tier}.svg`], tier }
}
