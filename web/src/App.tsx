import { useQuery } from '@tanstack/react-query'
import { History, House, Settings, TrendingUp } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, NavLink, Route, Routes, useLocation, useNavigate } from 'react-router'
import { setDog } from './i18n'
import { api, ApiError, useLive, type Setup } from './lib/api'
import Account from './pages/Account'
import Admin from './pages/Admin'
import Cameras from './pages/Cameras'
import HistoryPage from './pages/History'
import Home from './pages/Home'
import News from './pages/News'
import People from './pages/People'
import Phone from './pages/Phone'
import ProgressPage from './pages/Progress'
import Reactions from './pages/Reactions'
import SessionPage from './pages/Session'
import SignIn, { Invite, Welcome } from './pages/SignIn'
import States from './pages/States'
import SettingsPage, { Setting } from './pages/Settings'

/** Opened from the QR code: #camera/key. The part after # never reaches a server log. */
function Join() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [error, setError] = useState('')
  useEffect(() => {
    const [camera, key] = location.hash.slice(1).split('/')
    api('POST', '/camera-login', { camera, key }).then(
      () => navigate(`/film/${camera}`, { replace: true }),
      (e: ApiError) => setError(e.message),
    )
  }, [navigate])
  return <main className="page">{error && <p className="notice bad">{t(`error.${error}`)}</p>}</main>
}

/** Asks once whether this browser is signed in. */
function Gate() {
  const location = useLocation()
  const { data, error, isPending } = useQuery({ queryKey: ['setup'], queryFn: () => api<Setup>('GET', '/setup'), retry: false })
  if (isPending)
    return (
      <div className="splash">
        <img className="logo" src="/logo.png" alt="Doggofon" width="180" height="217" />
      </div>
    )
  if (error?.message === 'login_required') return <SignIn />
  return data?.admin && location.pathname === '/welcome' ? <Welcome setup={data} /> : <Main setup={data} />
}

function Main({ setup }: { setup?: Setup }) {
  const { t } = useTranslation()
  const live = useLive()
  const inside = /^\/(settings|news|cameras|reactions|calm|admin|account)/.test(useLocation().pathname)
  const dog = live.state?.dog ?? setup?.dog
  useEffect(() => {
    if (dog) setDog(dog)
  }, [dog])
  return (
    <div className="shell">
      <header>
        <Link to="/" className="home" aria-label={`Doggofon, ${t('nav.home')}`}>
          <img src="/icon.png" alt="" width="48" height="48" />
          <div>
            <strong>Doggofon</strong>
            <span>{t('app.tagline')}</span>
          </div>
        </Link>
        <nav>
          <NavLink to="/" end><House size={20} aria-hidden />{t('nav.home')}</NavLink>
          <NavLink to="/history"><History size={20} aria-hidden />{t('nav.history')}</NavLink>
          <NavLink to="/progress"><TrendingUp size={20} aria-hidden />{t('nav.progress')}</NavLink>
        </nav>
        <span className="tools">
          <NavLink to="/settings" className={inside ? 'active' : ''} aria-label={t('settings.title')} title={t('settings.title')}><Settings size={22} aria-hidden /></NavLink>
        </span>
      </header>
      <main className="page">
        {live.failed && <p className="notice bad" role="alert">{t('error.offline')}</p>}
        <Routes>
          <Route path="/" element={<Home state={live.state} />} />
          <Route path="/history" element={<HistoryPage />} />
          <Route path="/history/:id" element={<SessionPage running={live.state?.session?.id} />} />
          <Route path="/progress" element={<ProgressPage alone={!!live.state?.session} />} />
          <Route path="/settings" element={<SettingsPage setup={setup} version={live.state?.version} />} />
          <Route path="/news" element={<Setting><News /></Setting>} />
          <Route path="/cameras" element={<Setting><Cameras state={live.state} /></Setting>} />
          {setup?.admin && <Route path="/reactions" element={<Setting><Reactions /></Setting>} />}
          {setup?.admin && <Route path="/calm" element={<Setting><States /></Setting>} />}
          {setup?.admin && (setup.people || setup.provider) && <Route path="/people" element={<Setting><People setup={setup} /></Setting>} />}
          {setup?.admin && <Route path="/admin" element={<Setting><Admin setup={setup} /></Setting>} />}
          {setup?.user && <Route path="/account" element={<Setting><Account setup={setup} /></Setting>} />}
        </Routes>
      </main>
    </div>
  )
}

export default function App() {
  return (
    <Routes>
      <Route path="/join" element={<Join />} />
      <Route path="/film/:id" element={<Phone />} />
      <Route path="/signin" element={<SignIn />} />
      <Route path="/invite" element={<Invite />} />
      <Route path="*" element={<Gate />} />
    </Routes>
  )
}
