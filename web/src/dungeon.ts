import type { DungeonSlave, Expedition, FightResult, SlaveKind } from './types'

export const TEAM_SIZE = 3
export const POSITIONS = ['前排', '中排', '後排'] as const

const FRONT_FIRST: SlaveKind[] = ['guard', 'net', 'blade']

/** The team chosen last, or a sensible first one: one slave of each kind as far as possible, guards in front. */
export function currentTeam(last: number[], slaves: DungeonSlave[]): number[] {
  const known = last.filter((id) => slaves.some((s) => s.id === id))
  if (known.length > 0) return known
  const picked = FRONT_FIRST.flatMap((kind) => slaves.find((s) => s.kind === kind) ?? [])
  for (const s of slaves) if (picked.length < TEAM_SIZE && !picked.includes(s)) picked.push(s)
  return picked
    .slice(0, TEAM_SIZE)
    .sort((a, b) => FRONT_FIRST.indexOf(a.kind) - FRONT_FIRST.indexOf(b.kind))
    .map((s) => s.id)
}

/** Adds a slave behind the others, or removes it. A full team stays as it is, and the last member stays too. */
export function toggleMember(team: number[], id: number): number[] {
  if (team.includes(id)) return team.length > 1 ? team.filter((x) => x !== id) : team
  return team.length < TEAM_SIZE ? [...team, id] : team
}

/** Swaps a member with the one in front of it. */
export function moveForward(team: number[], index: number): number[] {
  if (index < 1 || index >= team.length) return team
  const out = [...team]
  ;[out[index - 1], out[index]] = [out[index], out[index - 1]]
  return out
}

/** The expeditions that can be started some seconds after the server answered, and the wait for one more (0 when none is missing). */
export function expeditionTries(e: Expedition, elapsed: number): { tries: number; wait: number } {
  if (e.tries >= e.max) return { tries: e.max, wait: 0 }
  if (elapsed < e.next_seconds) return { tries: e.tries, wait: e.next_seconds - elapsed }
  const since = elapsed - e.next_seconds
  const tries = e.tries + 1 + Math.floor(since / e.interval_seconds)
  return tries >= e.max ? { tries: e.max, wait: 0 } : { tries, wait: e.interval_seconds - (since % e.interval_seconds) }
}

/** What the player was looking at in the dungeon; null until they choose. */
export interface Choice {
  mode: 'climb' | 'expedition' | null
  floor: number | null
}

export function parseChoice(raw: string | null): Choice {
  try {
    const { mode, floor } = JSON.parse(raw ?? '') as Partial<Choice>
    return { mode: mode === 'climb' || mode === 'expedition' ? mode : null, floor: Number.isInteger(floor) ? floor! : null }
  } catch {
    return { mode: null, floor: null }
  }
}

/** What every fighter has left after the first `shown` strikes. */
export function hpAfter(result: FightResult, shown: number): number[] {
  const hp = [...result.team, ...result.monsters].map((c) => c.hp)
  for (const s of result.strikes.slice(0, shown)) hp[s.at] = s.hp_left
  return hp
}
