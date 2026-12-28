import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp, Move, PawPrint, Pencil, Plus, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, useAdmin, type Camera, type Place } from '../lib/api'
import { clock } from '../lib/format'
import { Confirm, Dialog, ErrorNote, Help } from './ui'

const arrows = [
  { name: 'up', pan: 0, tilt: 1, Symbol: ChevronUp },
  { name: 'left', pan: -1, tilt: 0, Symbol: ChevronLeft },
  { name: 'right', pan: 1, tilt: 0, Symbol: ChevronRight },
  { name: 'down', pan: 0, tilt: -1, Symbol: ChevronDown },
] as const
const speed = 0.5
/** One call turns the camera for a little more than a second, so it stops soon without us. */
const again = 500

/** Turns a camera as long as an arrow is held. It lies on the picture. */
export function Pad({ camera, onError }: { camera: string; onError: (e: Error | null) => void }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const held = useRef(0)
  const sent = useRef<Promise<unknown>>(Promise.resolve())
  const stop = () => {
    if (held.current % 2 === 0) return
    held.current++
    // Only after the last movement has arrived, or that would start the camera again.
    sent.current = sent.current.then(() => api('POST', `/cameras/${camera}/stop`)).catch(() => undefined)
  }
  const start = async (pan: number, tilt: number) => {
    stop()
    const mine = ++held.current
    onError(null)
    try {
      while (held.current === mine) {
        const move = sent.current.then(() => held.current === mine && api('POST', `/cameras/${camera}/move`, { pan: pan * speed, tilt: tilt * speed }))
        sent.current = move.catch(() => undefined)
        await move
        await new Promise((r) => setTimeout(r, again))
      }
    } catch (e) {
      if (held.current === mine) held.current++
      onError(e as Error)
    }
  }
  const last = useRef(stop)
  useEffect(() => { last.current = stop })
  useEffect(() => {
    const end = () => last.current()
    window.addEventListener('blur', end)
    return () => { window.removeEventListener('blur', end); end() }
  }, [])
  return (
    <>
      <button className="icon over turn" aria-label={t('steer.pad')} title={t('steer.pad')} aria-expanded={open} onClick={() => setOpen(!open)}><Move size={20} aria-hidden /></button>
      {open && (
        <div className="pad" role="group" aria-label={t('steer.pad')}>
          {arrows.map(({ name, pan, tilt, Symbol }) => (
            <button key={name} className={`icon over ${name}`} aria-label={t(`steer.${name}`)}
              onPointerDown={(e) => { if (e.button) return; e.currentTarget.setPointerCapture(e.pointerId); void start(pan, tilt) }}
              onPointerUp={stop} onPointerCancel={stop} onLostPointerCapture={stop} onContextMenu={(e) => e.preventDefault()}
              // From the keyboard one press is one small step.
              onClick={(e) => { if (e.detail === 0) { void start(pan, tilt); setTimeout(stop, 300) } }}>
              <Symbol size={24} aria-hidden />
            </button>
          ))}
        </div>
      )}
    </>
  )
}

/** Where a camera can look, and whether it follows the dog. */
export function Places({ camera, dog }: { camera: Camera; dog: string }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const key = ['places', camera.id]
  const [naming, setNaming] = useState(false)
  const admin = useAdmin()
  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState<Place | null>(null)
  const { data, error } = useQuery({ queryKey: key, queryFn: () => api<Place[]>('GET', `/cameras/${camera.id}/places`), enabled: camera.steer!.places })
  const go = useMutation({ mutationFn: (p: Place) => api('POST', `/cameras/${camera.id}/places/${encodeURIComponent(p.id)}/go`) })
  const follow = useMutation({ mutationFn: (on: boolean) => api('PUT', `/cameras/${camera.id}/follow`, { on }) })
  const test = useMutation({ mutationFn: (on: boolean) => api('PUT', `/cameras/${camera.id}/test`, { on }) })
  const until = camera.steer!.testUntil
  const save = useMutation({
    mutationFn: (name: string) => api('POST', `/cameras/${camera.id}/places`, { name }),
    onSuccess: () => { setNaming(false); return client.invalidateQueries({ queryKey: key }) },
  })
  const remove = useMutation({
    mutationFn: (p: Place) => api('DELETE', `/cameras/${camera.id}/places/${encodeURIComponent(p.id)}`),
    // Without this the dialog would come back with the next stored place.
    onSuccess: () => { if (data?.length === 1) setEditing(false) },
    onSettled: () => { setRemoving(null); return client.invalidateQueries({ queryKey: key }) },
  })
  const on = follow.isPending ? follow.variables : camera.steer!.follow
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    save.mutate(String(new FormData(e.currentTarget).get('name')))
  }
  return (
    <>
      {until && (
        <p className="testing" role="status"><span className="grow">{t('steer.testing', { time: clock(until) })}</span><button className="chip" disabled={test.isPending} onClick={() => test.mutate(false)}>{t('steer.testEnd')}</button></p>
      )}
      <div className="chips" role="group" aria-label={t('steer.places')}>
        <span className="row tight">
          <button className={`chip ${on ? 'on' : ''}`} aria-pressed={on} disabled={follow.isPending} onClick={() => follow.mutate(!on)}><PawPrint size={18} aria-hidden />{t('steer.follow', { dog })}</button>
          <Help>
            {t('steer.followHelp', { dog })}
            <span className="extra">{t('steer.testHelp', { dog })}</span>
            <button className="chip" disabled={!!until || test.isPending} onClick={(e) => { e.currentTarget.closest<HTMLElement>('[popover]')?.hidePopover(); test.mutate(true) }}>{t('steer.test')}</button>
          </Help>
        </span>
        {data?.map((p) => <button key={p.id} className="chip" disabled={go.isPending} onClick={() => go.mutate(p)}>{p.name}</button>)}
        {admin && data && <button className="chip" onClick={() => { save.reset(); setNaming(true) }}><Plus size={18} aria-hidden />{t('steer.save')}</button>}
        {admin && data && data.length > 0 && <button className="chip" onClick={() => { remove.reset(); setEditing(true) }}><Pencil size={18} aria-hidden />{t('steer.edit')}</button>}
      </div>
      <ErrorNote error={go.error ?? follow.error ?? test.error ?? error} />
      {naming && (
        <Dialog title={t('steer.save')} onClose={() => setNaming(false)}>
          <form onSubmit={submit}>
            <label className="field">{t('steer.saveHere')}<input name="name" required maxLength={30} placeholder={t('steer.placeholder')} autoComplete="off" /></label>
            <ErrorNote error={save.error} />
            <div className="actions">
              <button type="button" onClick={() => setNaming(false)}>{t('cameras.cancel')}</button>
              <button className="primary" disabled={save.isPending}>{t('steer.save')}</button>
            </div>
          </form>
        </Dialog>
      )}
      {editing && !removing && data && (
        <Dialog title={t('steer.places')} onClose={() => setEditing(false)}>
          <ErrorNote error={remove.error} />
          <ul className="list">
            {data.map((p) => (
              <li key={p.id} className="row"><span className="grow">{p.name}</span>
                <button className="icon" aria-label={t('steer.removeTitle', { name: p.name })} title={t('cameras.remove')} onClick={() => setRemoving(p)}><Trash2 size={20} aria-hidden /></button></li>
            ))}
          </ul>
        </Dialog>
      )}
      {removing && <Confirm title={t('steer.removeTitle', { name: removing.name })} text={t('steer.removeText')} action={t('cameras.remove')} busy={remove.isPending} onConfirm={() => remove.mutate(removing)} onClose={() => setRemoving(null)} />}
    </>
  )
}
