import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound, LockKeyhole, Smartphone, Video } from 'lucide-react'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Enroll } from '../components/Enroll'
import { ErrorNote, Help } from '../components/ui'
import { api, type Setup } from '../lib/api'
import { canPasskey, signInWithPasskey, type Target } from '../lib/passkey'

type Methods = { accounts: boolean; passkeys: boolean; setup: boolean; provider: boolean; providerName: string }

/** Set by /auth/login, or the page that somebody wanted to see. */
function targetHere(): Target {
  const q = new URLSearchParams(location.search)
  const challenge = q.get('challenge')
  if (challenge) return { challenge, device: q.get('device') ?? '' }
  return { next: q.get('next') ?? (location.pathname === '/signin' ? '/' : location.pathname) }
}

const go = (next: string) => location.assign(next)

/** The frame of all pages before the sign-in. */
function Step({ title, step, children }: { title: string; step?: number; children?: ReactNode }) {
  const { t } = useTranslation()
  return (
    <main className="page setup">
      <div className="brand"><img src="/icon.png" alt="" width="44" height="44" /><strong>Doggofon</strong></div>
      {step && <div className="steps" role="img" aria-label={t('welcome.step', { step, count: 3 })}>{[1, 2, 3].map((i) => <i key={i} className={i <= step ? 'on' : undefined} />)}</div>}
      <h1>{title}</h1>
      {children}
    </main>
  )
}

export default function SignIn() {
  const { t } = useTranslation()
  const { data, error } = useQuery({ queryKey: ['methods'], queryFn: () => api<Methods>('GET', '/auth/methods') })
  if (!data) return <main className="page empty"><Logo /><ErrorNote error={error} /></main>
  const target = targetHere()
  if (data.setup)
    return (
      <Step title={t('welcome.account')} step={1}>
        <Enroll passkeys={data.passkeys} target={target.challenge ? target : { next: '/welcome' }} onDone={go}
          claim={(f) => ({ code: String(f.get('code')), name: String(f.get('username')) })}>
          <div className="field">
            <span><label htmlFor="code">{t('welcome.code')}</label><Help>{t('welcome.codeHelp')}</Help></span>
            <input id="code" name="code" required inputMode="numeric" autoComplete="off" placeholder={t('welcome.codePlaceholder')} />
          </div>
          <label className="field">{t('welcome.name')}<input name="username" required maxLength={40} autoComplete="username" /></label>
        </Enroll>
      </Step>
    )
  return <Choice methods={data} target={target} />
}

const Logo = () => <h1><img className="logo" src="/logo.png" alt="Doggofon" width="180" height="217" /></h1>

function Choice({ methods, target }: { methods: Methods; target: Target }) {
  const { t, i18n } = useTranslation()
  const passkeys = methods.accounts && methods.passkeys && canPasskey()
  const [typing, setTyping] = useState(methods.accounts && !passkeys)
  const problem = new URLSearchParams(location.search).get('signin')
  const signIn = useMutation({
    mutationFn: (f?: FormData) => f ? api<{ next: string }>('POST', '/auth/password', { name: f.get('username'), password: f.get('password'), ...target }) : signInWithPasskey(target),
    onSuccess: (d) => go(d.next),
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    signIn.mutate(new FormData(e.currentTarget))
  }
  const provider = new URLSearchParams({ provider: '1', ...(target.challenge ? { app: '1', challenge: target.challenge, device: target.device ?? '' } : { next: target.next ?? '/' }) })
  return (
    <main className="page empty">
      <Logo />
      {problem && !signIn.error && <p className="notice bad" role="alert">{t(i18n.exists(`signin.${problem}`) ? `signin.${problem}` : 'signin.failed')}</p>}
      <div className="enroll">
        {typing && (
          <form className="enroll" onSubmit={submit}>
            <label className="field">{t('welcome.name')}<input name="username" required maxLength={40} autoComplete="username" autoFocus={passkeys} /></label>
            <label className="field">{t('signin.word')}<input name="password" type="password" required autoComplete="current-password" /></label>
            <ErrorNote error={signIn.error} />
            <button className="primary big" disabled={signIn.isPending}>{t('signin.button')}</button>
          </form>
        )}
        {!typing && <ErrorNote error={signIn.error} />}
        {passkeys && <button className={typing ? 'big' : 'primary big'} disabled={signIn.isPending} onClick={() => { setTyping(false); signIn.mutate(undefined) }}><KeyRound size={22} aria-hidden />{t('signin.passkey')}</button>}
        {methods.accounts && !typing && <button className="big" onClick={() => { signIn.reset(); setTyping(true) }}><LockKeyhole size={20} aria-hidden />{t('signin.password')}</button>}
        {methods.provider && <a className={`button big ${methods.accounts ? '' : 'primary'}`} href={`/auth/login?${provider}`}>{methods.providerName ? t('signin.provider', { name: methods.providerName }) : t('signin.button')}</a>}
      </div>
    </main>
  )
}

/** Opened from a link: #token. The part after # never reaches a server log. */
export function Invite() {
  const { t } = useTranslation()
  const [invite] = useState(() => location.hash.slice(1))
  const methods = useQuery({ queryKey: ['methods'], queryFn: () => api<Methods>('GET', '/auth/methods') })
  const { data, error } = useQuery({ queryKey: ['invite', invite], queryFn: () => api<{ name: string }>('POST', '/auth/enroll/check', { invite }), retry: false, staleTime: Infinity })
  if (error) return <Step title={t('invite.title')}><ErrorNote error={error} /></Step>
  if (!data || !methods.data) return null
  return (
    <Step title={t('invite.title')}>
      <Enroll passkeys={methods.data.passkeys} target={{ next: '/' }} onDone={go} claim={(f) => ({ invite, name: String(f.get('username')) })}>
        <label className="field">{t('welcome.name')}<input name="username" required maxLength={40} defaultValue={data.name} autoComplete="username" /></label>
      </Enroll>
    </Step>
  )
}

/** The rest of the setup, once the first account exists. */
export function Welcome({ setup }: { setup: Setup }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [dog, setName] = useState('')
  const save = useMutation({
    mutationFn: (name: string) => api('PUT', '/settings', { dog: name }),
    onSuccess: (_, name) => { setName(name.trim()); return client.invalidateQueries({ queryKey: ['setup'] }) },
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    save.mutate(String(new FormData(e.currentTarget).get('dog')))
  }
  if (!dog)
    return (
      <Step title={t('welcome.dog')} step={2}>
        <form className="enroll" onSubmit={submit}>
          <div className="card"><label className="field">{t('cameras.name')}<input name="dog" required maxLength={30} defaultValue={setup.dog} autoComplete="off" autoFocus /></label></div>
          <ErrorNote error={save.error} />
          <button className="primary big" disabled={save.isPending}>{t('welcome.next')}</button>
        </form>
      </Step>
    )
  return (
    <Step title={t('welcome.done', { dog })} step={3}>
      <div className="enroll">
        <Link to="/cameras?add" className="button primary big"><Video size={22} aria-hidden />{t('cameras.add')}</Link>
        {setup.appURL && <a href={setup.appURL} className="button big" target="_blank" rel="noreferrer"><Smartphone size={20} aria-hidden />{t('welcome.app')}</a>}
        <Link to="/" className="button big plain">{t('welcome.later')}</Link>
      </div>
    </Step>
  )
}
