import type { Roster } from './types'

/** What a player should know before selling a slave. `team` is undefined when it could not be loaded. */
export function sellWarnings(slaveId: number, roster: Roster, team: number[] | undefined, starterAvailable: boolean): string[] {
  const out: string[] = []
  const worn = roster.equipment.filter((e) => e.slave_id === slaveId).length
  if (worn > 0) out.push(`他身上的 ${worn} 件裝備會卸下，留在你的包裹。`)
  const only = roster.slaves.every((s) => s.id === slaveId)
  if (only) {
    out.push(`這是你唯一的奴隸，賣出後要${starterAvailable ? '到地下城領取免費的新手奴隸' : '有新的奴隸'}才能再戰鬥。`)
  } else if (team?.includes(slaveId)) {
    out.push(team.length === 1 ? '出戰隊伍只有他一人，賣出後會自動選其他奴隸上場。' : '他在地下城的出戰隊伍中，賣出後會離開隊伍。')
  }
  return out
}
