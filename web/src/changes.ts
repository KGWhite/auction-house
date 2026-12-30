import { useMutation, useMutationState, useQueryClient } from '@tanstack/react-query'
import { api, isOutcomeUnknown } from './api'
import { currentTeam } from './dungeon'
import type { Dungeon, Roster, Viewer } from './types'

// Changes to the team and to equipment. They outlive the view that made them:
// the player may be in another one by the time the server answers.

const teamKey = (viewer: Viewer) => ['save-team', viewer]
const gearKey = (viewer: Viewer) => ['save-gear', viewer]

// Both say how things should be, so they can be repeated. Changes of one kind are
// sent one after the other, so that a repeated one cannot undo a later one.
const lasting = (key: ReturnType<typeof teamKey>) => ({
  mutationKey: key,
  scope: { id: JSON.stringify(key) },
  retry: (failures: number, err: Error) => failures < 2 && isOutcomeUnknown(err),
})

/** The newest change of a kind, wherever it was made. */
function useLatest(mutationKey: ReturnType<typeof teamKey>) {
  return useMutationState({ filters: { mutationKey }, select: (m) => m.state }).at(-1)
}

/** The team as the player last arranged it, front to back; undefined while loading. */
export function useTeam(viewer: Viewer, dungeon: Dungeon | undefined): { team: number[] | undefined; error: Error | null } {
  const latest = useLatest(teamKey(viewer))
  const unsaved = latest?.status === 'pending' ? (latest.variables as number[]) : null
  return {
    team: dungeon && currentTeam(unsaved ?? dungeon.team, dungeon.slaves),
    error: latest?.status === 'error' ? latest.error : null,
  }
}

export function useSaveTeam(viewer: Viewer) {
  const queryClient = useQueryClient()
  const queryKey = ['dungeon', viewer]
  return useMutation({
    ...lasting(teamKey(viewer)),
    mutationFn: (team: number[]) => api.saveTeam(viewer, team),
    onSuccess: async (after) => {
      // A response still on its way may be older than this one.
      await queryClient.cancelQueries({ queryKey })
      queryClient.setQueryData(queryKey, after)
    },
    onSettled: () => void queryClient.invalidateQueries({ queryKey }),
  })
}

/** Whether a change of equipment is still being saved, or why the last one was not. */
export function useGearChange(viewer: Viewer): { saving: boolean; error: Error | null } {
  const latest = useLatest(gearKey(viewer))
  return { saving: latest?.status === 'pending', error: latest?.status === 'error' ? latest.error : null }
}

/** Runs a change of equipment that answers with the whole roster. */
export function useChangeGear<T>(viewer: Viewer, change: (what: T) => Promise<Roster>, onSaved: () => void) {
  const queryClient = useQueryClient()
  const queryKey = ['roster', viewer]
  return useMutation({
    ...lasting(gearKey(viewer)),
    gcTime: 60_000, // how long the dungeon tells of a failure
    mutationFn: change,
    onSuccess: async (after) => {
      await queryClient.cancelQueries({ queryKey })
      queryClient.setQueryData(queryKey, after)
      onSaved()
    },
    onError: () => void queryClient.invalidateQueries({ queryKey }),
    // The dungeon shows what the slaves fight with.
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['dungeon', viewer] }),
  })
}
