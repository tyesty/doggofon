import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, DoorClosed, DoorOpen } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { Band } from '../components/Band'
import { Headline } from '../components/Headline'
import { Live } from '../components/Live'
import { PlayVoice } from '../components/Soothing'
import { ErrorNote } from '../components/ui'
import { api, useAdmin, type Session, type SessionDetail, type SessionRow, type State } from '../lib/api'
import { clock, day, duration } from '../lib/format'
import { useView } from '../lib/view'

/** The running time in one strip. */
function SoFar({ id, now }: { id: number; now: string }) {
  const { t } = useTranslation()
  const { data } = useQuery({ queryKey: ['session', id], queryFn: () => api<SessionDetail>('GET', `/sessions/${id}`), refetchInterval: 5000 })
  if (!data) return null
  const n = data.summary.sounds.episodes
  const text = n ? t('home.sounds', { count: n }) : t('home.noSound')
  return (
    <Link to={`/history/${id}`} className="sofar">
      <Band session={data} end={Date.parse(now)} label={`${t('home.soFar')}: ${text}`} />
      <span className="row quiet"><time>{clock(data.start)}</time><span className="grow">{text}</span><span>{t('home.now')}</span></span>
    </Link>
  )
}

function Last() {
  const { t } = useTranslation()
  const { data } = useQuery({ queryKey: ['sessions', false], queryFn: () => api<SessionRow[]>('GET', '/sessions') })
  const s = data?.find((o) => o.end)
  if (!s) return null
  return (
    <ul className="card list">
      <li><Link to={`/history/${s.id}`}>
        <span className="grow"><span className="quiet">{t('home.last')}</span><strong>{s.name || day(s.start)}</strong><span className="quiet">{s.name && `${day(s.start)}, `}{clock(s.start)}–{clock(s.end!)}</span></span>
        <ChevronRight size={18} aria-hidden />
      </Link></li>
    </ul>
  )
}

export default function Home({ state }: { state: State | null }) {
  const { t } = useTranslation()
  const admin = useAdmin()
  const navigate = useNavigate()
  const client = useQueryClient()
  const toggle = useMutation({
    mutationFn: (action: 'start' | 'stop') => api<Session>('POST', `/session/${action}`),
    onSuccess: (s, action) => {
      void client.invalidateQueries()
      if (action === 'stop') void navigate(`/history/${s.id}`)
    },
  })
  const cameras = state?.cameras ?? []
  const view = useView(state)
  const shown = view.shown
  if (!state) return null
  if (!shown)
    return (
      <div className="empty">
        <img className="logo" src="/logo.png" alt="" width="180" height="229" />
        <h1>{t('home.noCameras')}</h1>
        {admin && <p>{t('home.noCamerasText')}</p>}
        {admin && <Link to="/cameras?add" className="button primary">{t('home.addCamera')}</Link>}
      </div>
    )
  const s = state.session
  // The voice comes from where the dog is, or else from any device that can play it.
  const speaker = shown.speaker ? shown : cameras.find((c) => c.speaker)
  const passed = s ? (Date.parse(state.now) - Date.parse(s.start)) / 1000 : 0
  return (
    <div className="now">
      <section className="hero">
        <Headline>{s ? state.mood.text : t('home.together')}</Headline>
        {!s && <p>{t('home.togetherText')}</p>}
        {s && <p>{t('home.sinceMood', { time: duration((Date.parse(state.now) - Date.parse(state.mood.since)) / 1000) })}, {t('home.aloneSince', { time: clock(s.start) })}</p>}
        {s && s.target > 0 && <p>{passed < s.target ? t('training.left', { goal: duration(s.target), time: duration(s.target - passed) }) : t('training.done', { goal: duration(s.target) })}</p>}
      </section>
      <Live cameras={cameras} shown={shown} view={view} open={!!s} dog={state.dog} />
      <section className="act">
        {s && <SoFar id={s.id} now={state.now} />}
        <ErrorNote error={toggle.error} />
        <div className="duo">
          {speaker && <PlayVoice key={speaker.id} camera={speaker.id} />}
          <button className="primary" disabled={toggle.isPending} onClick={() => toggle.mutate(s ? 'stop' : 'start')}>
            {s ? <DoorOpen size={22} aria-hidden /> : <DoorClosed size={22} aria-hidden />}{t(s ? 'home.stop' : 'home.start')}
          </button>
        </div>
        {!s && <Last />}
      </section>
    </div>
  )
}
