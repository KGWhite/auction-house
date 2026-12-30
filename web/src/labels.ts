import type { BidResponse, SlaveKind, SortKey, Stats, TimeBand } from './types'
import { ApiError, isOutcomeUnknown } from './api'
import { formatGold } from './format'

export const ITEM_TYPE_LABELS: Record<string, string> = {
  weapon: '武器',
  shield: '盾牌',
  armor: '護甲',
  helmet: '頭盔',
  gloves: '手套',
  boots: '靴子',
  ring: '戒指',
  amulet: '護身符',
}

export const ITEM_TYPES = Object.keys(ITEM_TYPE_LABELS)

export const STAT_LABELS: Record<keyof Stats, string> = { attack: '攻擊', defense: '防禦', agility: '敏捷' }

export const STAT_KEYS = Object.keys(STAT_LABELS) as (keyof Stats)[]

/** What each kind of slave does in the dungeon; the numbers are those of internal/dungeon/battle.go. */
export const KIND_RULES: Record<SlaveKind, { label: string; rule: string }> = {
  blade: { label: '劍鬥士', rule: '攻擊最高' },
  guard: { label: '盾鬥士', rule: '後方有同伴時，受傷少 20%' },
  net: { label: '網鬥士', rule: '擊中後，對方下一擊減弱 30%' },
}

export const SORT_LABELS: Record<SortKey, string> = {
  ending: '結標時間（近→遠）',
  price_asc: '價格（低→高）',
  price_desc: '價格（高→低）',
  level_desc: '物品等級（高→低）',
}

export const TIME_BAND_LABELS: Record<TimeBand, string> = {
  very_short: '非常短',
  short: '短',
  medium: '中等',
  long: '長',
  very_long: '非常長',
}

/** Tailwind classes for the time band badge: red, yellow, then grey for the rest. */
export const TIME_BAND_STYLES: Record<TimeBand, string> = {
  very_short: 'bg-pompeii text-white ring-pompeii-dark',
  short: 'bg-[#f6d27a] text-[#5a3405] ring-[#c8922f]',
  medium: 'bg-slab-dim text-ink-soft ring-edge',
  long: 'bg-slab-dim text-ink-soft ring-edge',
  very_long: 'bg-slab-dim text-ink-soft ring-edge',
}

export function itemTypeLabel(type: string): string {
  return type === 'slave' ? '奴隸' : (ITEM_TYPE_LABELS[type] ?? type)
}

export function bracketLabel(bracket: number): string {
  return `${bracket * 10}–${bracket * 10 + 9} 級`
}

/** Chinese message for a failed request. */
export function errorMessage(err: unknown): string {
  if (!(err instanceof ApiError)) return '發生未知錯誤，請稍後再試'
  switch (err.code) {
    case 'bid_too_low':
      return err.minNextBid !== undefined
        ? `出價過低，最低下一口價已更新為 ${err.minNextBid.toLocaleString('zh-TW')}`
        : '出價過低'
    case 'already_top_bidder':
      return '你已經是最高出價者'
    case 'auction_ended':
      return '拍賣已結束'
    case 'no_bids':
      return '還沒有人出價，不能結標'
    case 'auction_contested':
      return '有其他玩家出過價，不能提前結標'
    case 'insufficient_gold':
      return '可用金幣不足，點上方的「如何賺金幣」看看'
    case 'level_bracket_mismatch':
      return '你只能對自己等級區間的拍賣出價'
    case 'auction_not_found':
      return '找不到這場拍賣'
    case 'item_not_found':
      return '找不到這件物品'
    case 'item_worn':
      return '有奴隸正穿著這件裝備，請先卸下'
    case 'not_sellable':
      return '這件物品不能賣出'
    case 'slave_not_found':
      return '找不到這名奴隸'
    case 'unauthorized':
      return '請先登入'
    case 'invalid_credentials':
      return '名稱或密碼錯誤'
    case 'name_taken':
      return '這個名稱已經有人使用'
    case 'invalid_name':
      return '名稱需為 2–20 個字，只能使用文字、數字、- 和 _'
    case 'invalid_password':
      return '密碼至少 8 個字，且不能過長'
    case 'too_many_attempts':
      return '密碼嘗試次數過多，請 5 分鐘後再試'
    case 'wrong_password':
      return '目前的密碼不正確'
    case 'rate_limited':
      return '操作太頻繁，請稍後再試'
    case 'too_many_registrations':
      return '這個網路最近建立了太多帳號，請稍後再試'
    case 'server_busy':
      return '目前登入人數過多，請稍後再試'
    case 'supply_not_ready':
      return '補給還不能領取'
    case 'invalid_team':
      return '請選 1 到 3 名奴隸'
    case 'wrong_floor':
      return '這一層已經打過了，請挑戰下一層'
    case 'no_tries_left':
      return '今天的失敗機會用完了，明天再來'
    case 'floor_not_beaten':
      return '要先通過這一層才能遠征'
    case 'no_expeditions_left':
      return '遠征次數用完了，請等它恢復'
    case 'starter_taken':
      return '你已經領過新手奴隸'
    case 'missing_idempotency_key':
    case 'idempotency_key_reused':
    case 'invalid_request':
      return '請求格式錯誤'
    case 'network_error':
      return '網路連線失敗，請稍後再試'
    default:
      return `發生錯誤（${err.code}）`
  }
}

/** Message for an accepted bid; a retried bid may have been outbid in the meantime. */
export function bidAcceptedMessage(res: BidResponse): string {
  const amount = formatGold(res.amount)
  return res.current_price > res.amount ? `先前的出價 ${amount} 已成立，但已被超越` : `出價成功：${amount}`
}

/** Message for a failed bid; when the outcome is unknown, retrying the same amount is safe. */
export function bidErrorMessage(err: unknown): string {
  return isOutcomeUnknown(err) ? '無法確認出價是否成立，可用相同金額再試一次，不會重複出價' : errorMessage(err)
}
