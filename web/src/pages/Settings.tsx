import { Bell, Cctv, ChevronLeft, ChevronRight, CircleUser, Moon, Settings, Sparkles, Users } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Help } from '../components/ui'
import type { Setup } from '../lib/api'
import { load, save } from '../lib/view'

type Entry = [to: string, icon: ReactNode, name: string, text: string]

export default function SettingsPage({ setup, version }: { setup?: Setup; version?: string }) {
  const { t } = useTranslation()
  const rows: Entry[] = [
    ['/cameras', <Cctv size={22} />, t('nav.cameras'), t(setup?.admin ? 'settings.cameras' : 'settings.camerasView')],
  ]
  if (setup?.admin) rows.push(
    ['/reactions', <Bell size={22} />, t('nav.reactions'), t('settings.reactions')],
    ['/calm', <Moon size={22} />, t('states.title'), t('settings.calm')],
    ...(setup.people || setup.provider ? [['/people', <Users size={22} />, t('people.title'), t('settings.people')] satisfies Entry] : []),
    ['/admin', <Settings size={22} />, t('admin.title'), t('settings.admin')],
  )
  if (setup?.user) rows.push(['/account', <CircleUser size={22} />, t('nav.account'), t('settings.account')])
  rows.push(['/news', <Sparkles size={22} />, t('news.title'), t('settings.news')])
  return (
    <>
      <h1>{t('settings.title')}</h1>
      <ul className="card list">
        {rows.map(([to, icon, name, text]) => (
          <li key={to}><Link to={to}><span className="quiet" aria-hidden>{icon}</span><span className="grow"><strong>{name}</strong><span className="quiet">{text}</span></span><ChevronRight size={18} aria-hidden /></Link></li>
        ))}
      </ul>
      <Direct />
      {version && <p className="quiet">{t('settings.version', { version })} · <a href="/licenses.txt">{t('settings.licenses')}</a> · <a href="https://github.com/tyesty/doggofon">{t('settings.source')}</a></p>}
    </>
  )
}

/** Chooses for this device whether the live picture waits to be asked for. */
function Direct() {
  const { t } = useTranslation()
  const [on, setOn] = useState(() => load().direct)
  return (
    <div className="card row toggle">
      <label className="row grow"><span className="grow">{t('settings.direct')}</span>
        <input type="checkbox" role="switch" checked={on} onChange={(e) => { setOn(e.target.checked); save({ ...load(), direct: e.target.checked }) }} />
      </label>
      <Help>{t('settings.directHelp')}</Help>
    </div>
  )
}

/** A page that is reached through the settings. */
export function Setting({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  return <><Link to="/settings" className="back"><ChevronLeft size={18} aria-hidden />{t('settings.title')}</Link>{children}</>
}
