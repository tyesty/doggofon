import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Megaphone, Mic, Play, Square, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError, type Soothe, type Voice } from '../lib/api'
import { duration } from '../lib/format'
import { Confirm, Dialog, ErrorNote, Help } from './ui'

const useSoothe = () => useQuery({ queryKey: ['soothe'], queryFn: () => api<Soothe>('GET', '/soothe') })

/** Plays a recording on one camera, after asking which one when there are several. */
export function PlayVoice({ camera }: { camera: string }) {
  const { t } = useTranslation()
  const { data } = useSoothe()
  const [asking, setAsking] = useState(false)
  const play = useMutation({ mutationFn: (voice: number) => api('POST', `/cameras/${camera}/play`, { voice }), onSuccess: () => setAsking(false) })
  if (!data) return null
  if (!data.voices.length) return <Link className="button" to="/reactions"><Mic size={18} aria-hidden />{t('soothe.record')}</Link>
  return (
    <>
      <button disabled={play.isPending} onClick={() => (data.voices.length === 1 ? play.mutate(data.voices[0].id) : setAsking(true))}><Megaphone size={18} aria-hidden />{t('soothe.play')}</button>
      {play.isSuccess && <p className="quiet" role="status">{t('soothe.played')}</p>}
      {!asking && <ErrorNote error={play.error} />}
      {asking && (
        <Dialog title={t('soothe.pick')} onClose={() => setAsking(false)}>
          <ul className="list">
            {data.voices.map((v) => <li key={v.id}><button disabled={play.isPending} onClick={() => play.mutate(v.id)}><span className="grow"><strong>{v.name}</strong><span className="quiet">{duration(v.seconds)}</span></span><Megaphone size={18} aria-hidden /></button></li>)}
          </ul>
          <ErrorNote error={play.error} />
          <div className="actions"><button onClick={() => setAsking(false)}>{t('cameras.cancel')}</button></div>
        </Dialog>
      )}
    </>
  )
}

function Recorder({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const recorder = useRef<MediaRecorder>(null)
  const [seconds, setSeconds] = useState<number | null>(null)
  const [sound, setSound] = useState<{ blob: Blob; url: string } | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const save = useMutation({
    mutationFn: (name: string) => api('POST', `/voices?${new URLSearchParams({ name })}`, sound!.blob),
    onSuccess: () => { void client.invalidateQueries({ queryKey: ['soothe'] }); onClose() },
  })
  const running = seconds !== null
  useEffect(() => {
    if (!running) return
    const timer = setInterval(() => setSeconds((s) => (s ?? 0) + 1), 1000)
    return () => clearInterval(timer)
  }, [running])
  useEffect(() => { if (seconds !== null && seconds >= 60) recorder.current?.stop() }, [seconds])
  // Closing the dialog must not leave the microphone on.
  useEffect(() => () => recorder.current?.stream.getTracks().forEach((track) => track.stop()), [])
  useEffect(() => () => { if (sound) URL.revokeObjectURL(sound.url) }, [sound])
  const start = async () => {
    setError(null)
    setSound(null)
    try {
      const media = await navigator.mediaDevices.getUserMedia({ audio: true })
      const parts: Blob[] = []
      const r = new MediaRecorder(media)
      r.ondataavailable = (e) => parts.push(e.data)
      r.onstop = () => {
        media.getTracks().forEach((track) => track.stop())
        const blob = new Blob(parts, { type: r.mimeType })
        setSound({ blob, url: URL.createObjectURL(blob) })
        setSeconds(null)
      }
      recorder.current = r
      r.start()
      setSeconds(0)
    } catch {
      setError(new ApiError('no_microphone'))
    }
  }
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    save.mutate(String(new FormData(e.currentTarget).get('name')))
  }
  return (
    <Dialog title={t('soothe.record')} onClose={onClose}>
      <p>{t('soothe.recordHint')}</p>
      <form onSubmit={submit}>
        {sound ? <audio controls src={sound.url} style={{ width: '100%' }} />
          : <button type="button" className={running ? 'danger big' : 'primary big'} onClick={() => (running ? recorder.current?.stop() : void start())}>
              {running ? <Square size={20} aria-hidden /> : <Mic size={20} aria-hidden />}{running ? `${t('soothe.stop')} (${duration(seconds)})` : t('soothe.record')}
            </button>}
        {sound && <label className="field">{t('soothe.name')}<input name="name" required maxLength={30} placeholder={t('soothe.namePlaceholder')} autoComplete="off" autoFocus /></label>}
        <ErrorNote error={error ?? save.error} />
        <div className="actions">
          <button type="button" onClick={onClose}>{t('cameras.cancel')}</button>
          {sound && <button type="button" onClick={() => void start()}>{t('soothe.again')}</button>}
          {sound && <button className="primary" disabled={save.isPending}>{t('soothe.save')}</button>}
        </div>
      </form>
    </Dialog>
  )
}

/** The recordings for the dog and whether Doggofon plays one by itself. */
export function Soothing() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data, error } = useSoothe()
  const [recording, setRecording] = useState(false)
  const [asking, setAsking] = useState<Voice | null>(null)
  const audio = useRef<HTMLAudioElement>(null)
  const done = () => client.invalidateQueries({ queryKey: ['soothe'] })
  const set = useMutation({ mutationFn: (v: { auto: boolean; voice: number }) => api('PUT', '/soothe', v), onSettled: done })
  const remove = useMutation({ mutationFn: (id: number) => api('DELETE', `/voices/${id}`), onSuccess: () => setAsking(null), onSettled: done })
  if (!data) return <ErrorNote error={error} />
  const now = set.isPending ? set.variables : data
  return (
    <section className="stack">
      <h2 className="row">{t('soothe.title')}<Help>{t('soothe.help')}</Help></h2>
      <ul className="card list">
        {!data.voices.length && <li className="row quiet">{t('soothe.none')}</li>}
        {data.voices.map((v) => (
          <li key={v.id} className="row">
            <span className="grow"><strong>{v.name}</strong><span className="quiet">{duration(v.seconds)}</span></span>
            <button className="icon" aria-label={`${t('soothe.listen')}: ${v.name}`} title={t('soothe.listen')} onClick={() => { audio.current!.src = `/api/voices/${v.id}`; void audio.current!.play() }}><Play size={20} aria-hidden /></button>
            <button className="icon" aria-label={`${t('soothe.delete')}: ${v.name}`} title={t('soothe.delete')} onClick={() => setAsking(v)}><Trash2 size={20} aria-hidden /></button>
          </li>
        ))}
        {data.voices.length > 0 && (
          <>
            <li className="row pick">
              <span className="grow row" style={{ display: 'flex' }}>{t('soothe.auto')}<Help>{t('soothe.autoHelp')}</Help></span>
              <select aria-label={t('soothe.auto')} value={now.auto ? now.voice : 0} onChange={(e) => set.mutate({ auto: e.target.value !== '0', voice: Number(e.target.value) || data.voice })}>
                <option value={0}>{t('reactions.off')}</option>
                {data.voices.map((v) => <option key={v.id} value={v.id}>{v.name}</option>)}
              </select>
            </li>
          </>
        )}
      </ul>
      <button style={{ justifySelf: 'start' }} onClick={() => setRecording(true)}><Mic size={18} aria-hidden />{t('soothe.record')}</button>
      <audio ref={audio} hidden />
      <ErrorNote error={set.error} />
      {recording && <Recorder onClose={() => setRecording(false)} />}
      {asking && <Confirm title={t('soothe.deleteTitle', { name: asking.name })} text={t('soothe.deleteText')} action={t('soothe.delete')} busy={remove.isPending} onConfirm={() => remove.mutate(asking.id)} onClose={() => setAsking(null)} />}
    </section>
  )
}
