import type { Dungeon, Roster } from './types'

/** What a player should know before selling a slave. Without `dungeon` (it failed to load) the team is not mentioned. */
export function sellWarnings(slaveId: number, roster: Roster, dungeon: Pick<Dungeon, 'team' | 'starter_available'> | undefined): string[] {
  const out: string[] = []
  const worn = roster.equipment.filter((e) => e.slave_id === slaveId).length
  if (worn > 0) out.push(`他身上的 ${worn} 件裝備會卸下，留在你的包裹。`)
  if (dungeon?.team.includes(slaveId)) out.push('他在地下城的出戰隊伍中，賣出後隊伍會少一人。')
  if (roster.slaves.every((s) => s.id === slaveId)) {
    out.push(`這是你唯一的奴隸，賣出後要${dungeon?.starter_available ? '到地下城領取免費的新手奴隸' : '有新的奴隸'}才能再戰鬥。`)
  }
  return out
}
