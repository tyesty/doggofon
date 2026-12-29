import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'

export type Camera = {
  id: string
  name: string
  kind: string
  kindName: string
  /** A phone films for this camera and has to be connected. */
  publishes: boolean
  picture: boolean
  sound: boolean
  activity: 'unknown' | 'resting' | 'moving' | 'motion'
  /** The dog was recognised lately. */
  dog: boolean
  /** The camera can play a voice right now. */
  speaker: boolean
  /** Only of devices that report it. */
  battery: { level: number; charging: boolean; low: boolean } | null
  /** Only of cameras that can be turned. */
  steer: { places: boolean; follow: boolean; testUntil?: string } | null
  /** The camera can give a treat. */
  treat: boolean
  /** It delivered in this session and now gives nothing any more. */
  lost: boolean
  heard: string
  heardName: string
  otherNames: string[]
  level: number
  motion: number
}
export type Place = { id: string; name: string }
export type Session = { id: number; start: string; end: string | null; target: number }
export type Tone = 'sound' | 'motion' | 'calm' | 'gap' | 'other'
export type Mood = { kind: string; tone: Tone; text: string; since: string }
export type State = { now: string; cameras: Camera[]; session: Session | null; mood: Mood; dog: string; /** The camera on which something is happening. */ focus: string; /** The release that runs. */ version: string }
export type Summary = {
  seconds: number
  calm: number
  percent: number
  unknown: number
  longestCalm: number
  firstSound: number
  /** Seconds until the dog came to rest, -1 when it did not or nobody can say. */
  settled: number
  /** The dog clearly never came to rest. */
  restless: boolean
  sounds: { seconds: number; episodes: number }
  totals: Record<string, { seconds: number; episodes: number }>
}
export type SessionRow = Session & { name: string; labels: string[]; archived: boolean; summary: Summary }
export type DoggofonEvent = { id: number; camera: string; kind: string; name: string; tone: Tone; gap: boolean; start: string; end: string; peak: number; clip: boolean; labels: string[]; dog: boolean; before: { name: string; seconds: number }[]; suggested: string; views: View[]; parts: { camera: string; start: string; end: string }[] }
/** The recording of one camera. */
export type View = { id: number; camera: string; name: string; clip: boolean }
/** An event in the search results, with the session it belongs to. */
export type FoundEvent = DoggofonEvent & { session: number; sessionName: string }
export type Label = { name: string; count: number }
export type Sample = { camera: string; at: string; level: number; motion: number }
export type SessionDetail = SessionRow & { cameras: Record<string, string>; events: DoggofonEvent[]; samples: Sample[]; others: { name: string; count: number }[]; details: Details; headline: string }
export type Details = { cameras: { id: string; name: string; kind: string; kindName: string; icon: Icon; signal: number; missing: number; events: number }[]; clips: number; bytes: number; kept: number; until: string | null }
export type Stats = { version: string; clips: number; bytes: number; free: number; total: number; keepDays: number }
export type ClipSpan = { before: number; after: number; max: number }
export type Reaction = { kind: string; group: string; name: string; choices: string[]; value: string }
/** A state that people made themselves. It has no id until it is saved. */
export type OwnState = { id: number; name: string; when: string[]; /** 0: at once, or for so many minutes. */ times: number; minutes: number; calm: boolean; notify: boolean }
export type States = {
  profile: string
  profiles: { id: string; name: string; text: string }[]
  /** How everything counts now, and how it does with the profile "own". */
  rated: { kind: string; name: string; calm: boolean; own: boolean }[]
  own: OwnState[]
  templates: OwnState[]
  kinds: { kind: string; name: string }[]
  maxStates: number
  times: number[]
  minutes: number[]
}
export type Point = { id: number; start: string; name: string; seconds: number; percent: number; quiet: number; silent: boolean; settled: number | null; restless: boolean }
export type Week = { start: string; sessions: number; percent: number; quiet: number; settled: number | null }
export type Progress = { sessions: Point[]; weeks: Week[]; skipped: number; sounds: number; unclear: number; triggers: Label[]; labels: Label[] }
export type Training = { goal: number; next: number; reason: string; best: number; trials: { id: number; start: string; target: number; lasted: number; first: number }[] }
export type Voice = { id: number; name: string; seconds: number }
export type Soothe = { auto: boolean; voice: number; voices: Voice[] }
export type Icon = 'phone' | 'camera' | 'film'
export type Field = { key: string; type: 'text' | 'secret' | 'choice'; label: string; help: string; placeholder: string; options: string[]; later: boolean }
export type CameraKind = { kind: string; name: string; icon: Icon; publishes: boolean; fields: Field[] }
export type Setup = { kinds: CameraKind[]; user: { name: string; account?: string } | null; admin: boolean; dog: string; /** Doggofon has accounts of its own. */ people: boolean; /** What the sign-in provider is called, "" without one. */ provider: string; appURL: string; /** The servers of a push relay are managed here. */ servers: boolean }

/** Whether this person may change settings. The server checks it as well. */
export const useAdmin = () => useQuery({ queryKey: ['setup'], queryFn: () => api<Setup>('GET', '/setup'), staleTime: 60e3, retry: false }).data?.admin ?? false

export class ApiError extends Error {}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  let r: Response
  try {
    r = await fetch(path.startsWith('/auth/') ? path : '/api' + path, { method, body: body === undefined || body instanceof Blob ? body : JSON.stringify(body) })
  } catch {
    throw new ApiError('offline')
  }
  if (!r.ok) throw new ApiError((await r.json().catch(() => ({ error: 'internal' }))).error)
  return r.status === 204 ? (undefined as T) : r.json()
}

/** How long the connection may be gone before anybody hears of it. */
const GRACE = 10_000

/** Live state; null when it is older than GRACE, so nothing outdated is ever shown as current. */
export function useLive(): { state: State | null; failed: boolean } {
  const [state, setState] = useState<State | null>(null)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let source: EventSource | undefined
    let timer: ReturnType<typeof setTimeout>
    let seen = 0
    // Since when it should work: the last message, or the moment somebody looks again.
    let since = 0
    const lost = () => {
      source?.close()
      clearTimeout(timer)
      if (Date.now() - seen > GRACE) setState(null)
      const down = Date.now() - since > GRACE
      if (down) setFailed(true)
      timer = setTimeout(open, down ? 2000 : 500)
    }
    const open = () => {
      source?.close()
      clearTimeout(timer)
      source = new EventSource('/api/live')
      timer = setTimeout(lost, 6000)
      source.onmessage = (m) => {
        clearTimeout(timer)
        timer = setTimeout(lost, 6000)
        seen = since = Date.now()
        setState(JSON.parse(m.data))
        setFailed(false)
      }
      source.onerror = lost
    }
    // A computer that slept or a page from the background has lost its connection, which says nothing about Doggofon.
    const wake = () => {
      if (document.hidden || Date.now() - seen < 3000) return
      if (Date.now() - seen > GRACE) setState(null)
      if (seen) since = Date.now()
      setFailed(false)
      open()
    }
    open()
    document.addEventListener('visibilitychange', wake)
    window.addEventListener('online', wake)
    return () => {
      document.removeEventListener('visibilitychange', wake)
      window.removeEventListener('online', wake)
      clearTimeout(timer)
      source?.close()
    }
  }, [])
  return { state, failed }
}

/** What one version brought. */
export type Release = { version: string; date: string; items: string[] }
