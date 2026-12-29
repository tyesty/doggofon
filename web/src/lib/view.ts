import { useState } from 'react'
import type { Camera, State } from './api'

/** What the live picture shows: the camera where something happens, several at once, or one by its id. */
export type LiveView = 'auto' | 'grid' | (string & {})

const key = 'doggofon.live'
type Kept = { grid: boolean; hidden: string[]; direct: boolean }

export function load(): Kept {
  try {
    const v = JSON.parse(localStorage.getItem(key) ?? '') as Partial<Kept>
    return { grid: v.grid === true, hidden: Array.isArray(v.hidden) ? v.hidden : [], direct: v.direct === true }
  } catch {
    return { grid: false, hidden: [], direct: false }
  }
}

export function save(next: Kept) {
  try { localStorage.setItem(key, JSON.stringify(next)) } catch { /* private window */ }
}

/** Whether there is anything to see of a camera, or was until just now. */
export const here = (c: Camera) => c.picture || c.sound || c.lost

/** Remembers on this device how people like to look; a single camera is only for the moment. */
export function useView(state: State | null) {
  const [kept, setKept] = useState(load)
  const [view, setView] = useState<LiveView>(kept.grid ? 'grid' : 'auto')
  const keep = (next: Kept) => {
    setKept(next)
    save(next)
  }
  const cameras = state?.cameras ?? []
  // One that is switched off cannot be chosen, so it must not stay chosen either.
  const there = cameras.filter(here)
  const find = (id: string) => there.find((c) => c.id === id)
  const single = view === 'grid' ? undefined : find(view)
  return {
    view: there.length > 1 && (view === 'grid' || single) ? view : 'auto',
    /** Whether the picture comes by itself, even while somebody is at home. */
    direct: kept.direct,
    /** The one large picture, or the most interesting one of several. */
    shown: single ?? find(state?.focus ?? '') ?? there.find((c) => c.picture) ?? there.at(0) ?? cameras.at(0),
    // A new camera shows up by itself, so the hidden ones are kept and not the shown ones.
    tiles: there.filter((c) => !kept.hidden.includes(c.id)),
    pick: (next: LiveView) => {
      setView(next)
      if (next === 'auto' || next === 'grid') keep({ ...kept, grid: next === 'grid' })
    },
    toggle: (id: string) => keep({ ...kept, hidden: kept.hidden.includes(id) ? kept.hidden.filter((o) => o !== id) : [...kept.hidden, id] }),
  }
}
export type View = ReturnType<typeof useView>
