import { describe, expect, it } from 'vitest'
import { currentTeam, expeditionTries, hpAfter, moveForward, parseChoice, toggleMember } from './dungeon'
import type { Combatant, DungeonSlave, FightResult, SlaveKind } from './types'

const stats = { attack: 1, defense: 1, agility: 1 }
const slave = (id: number, kind: SlaveKind): DungeonSlave => ({ id, kind, name: `s${id}`, level: 1, stats, hp: 4 })

describe('team', () => {
  it('starts with the last team, without slaves that are not there', () => {
    expect(currentTeam([3, 9, 1], [slave(1, 'blade'), slave(3, 'blade')])).toEqual([3, 1])
  })
  it('otherwise mixes the kinds and puts a guard in front', () => {
    expect(currentTeam([], [slave(1, 'blade'), slave(2, 'blade'), slave(3, 'net'), slave(4, 'guard')])).toEqual([4, 3, 1])
    expect(currentTeam([], [slave(1, 'blade'), slave(2, 'blade'), slave(3, 'guard')])).toEqual([3, 1, 2])
    expect(currentTeam([], [])).toEqual([])
  })
  it('adds up to three slaves and removes them again', () => {
    expect(toggleMember([1, 2], 3)).toEqual([1, 2, 3])
    expect(toggleMember([1, 2, 3], 4)).toEqual([1, 2, 3])
    expect(toggleMember([1, 2, 3], 2)).toEqual([1, 3])
    expect(toggleMember([1], 1)).toEqual([1])
  })
  it('moves a member forward', () => {
    expect(moveForward([1, 2, 3], 2)).toEqual([1, 3, 2])
    expect(moveForward([1, 2, 3], 0)).toEqual([1, 2, 3])
  })
})

it('reads the remembered tab and floor, whatever is stored', () => {
  expect(parseChoice('{"mode":"expedition","floor":7}')).toEqual({ mode: 'expedition', floor: 7 })
  for (const raw of [null, '', 'x', 'null', '{}', '{"mode":"x","floor":"7"}']) expect(parseChoice(raw)).toEqual({ mode: null, floor: null })
})

it('brings expeditions back while the page is open', () => {
  const e = { tries: 1, max: 4, next_seconds: 50, interval_seconds: 100, gold: [65] }
  expect([0, 49, 50, 149, 150, 250, 9999].map((s) => expeditionTries(e, s))).toEqual([
    { tries: 1, wait: 50 }, { tries: 1, wait: 1 }, { tries: 2, wait: 100 }, { tries: 2, wait: 1 }, { tries: 3, wait: 100 }, { tries: 4, wait: 0 }, { tries: 4, wait: 0 },
  ])
  expect(expeditionTries({ ...e, tries: 4, next_seconds: 0 }, 500)).toEqual({ tries: 4, wait: 0 })
})

it('follows the hit points through a fight', () => {
  const c = (hp: number): Combatant => ({ name: 'x', level: 1, stats, hp })
  const fight: FightResult = {
    floor: 1, won: true, gold: 120, team: [c(50)], monsters: [c(30)],
    strikes: [
      { round: 1, by: 0, at: 1, damage: 20, hp_left: 10 },
      { round: 1, by: 1, at: 0, damage: 5, hp_left: 45 },
      { round: 2, by: 0, at: 1, damage: 10, hp_left: 0 },
    ],
  }
  expect([0, 1, 2, 3].map((n) => hpAfter(fight, n))).toEqual([[50, 30], [50, 10], [45, 10], [45, 0]])
})
