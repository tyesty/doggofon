import { useMutation } from '@tanstack/react-query'
import { KeyRound, LockKeyhole } from 'lucide-react'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../lib/api'
import { canPasskey, createPasskey, type Claim, type Target } from '../lib/passkey'
import { ErrorNote } from './ui'

/** Asks for whatever comes before (children) and for a passkey or a password. */
export function Enroll({ passkeys, claim, target, children, onDone }: { passkeys: boolean; claim: (form: FormData) => Claim; target?: Target; children?: ReactNode; onDone: (next: string) => void }) {
  const { t } = useTranslation()
  const offered = passkeys && canPasskey()
  const [typing, setTyping] = useState(!offered)
  const save = useMutation({
    mutationFn: (f: FormData) => f.has('password') ? api<{ next: string }>('POST', '/auth/enroll/password', { ...claim(f), password: f.get('password'), ...target }) : createPasskey(claim(f), target),
    onSuccess: (d) => onDone(d.next),
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    save.mutate(new FormData(e.currentTarget))
  }
  return (
    <form className="enroll" onSubmit={submit}>
      {(children || typing) && (
        <div className="card">
          {children}
          {typing && <label className="field">{t('enroll.new')}<input name="password" type="password" required minLength={10} maxLength={200} autoComplete="new-password" autoFocus={offered} /><span className="quiet">{t('enroll.rule')}</span></label>}
        </div>
      )}
      <ErrorNote error={save.error} />
      {typing ? (
        <>
          <button key="save" className="primary big" disabled={save.isPending}>{t('enroll.savePassword')}</button>
          {offered && <button type="button" className="big" onClick={() => { save.reset(); setTyping(false) }}><KeyRound size={20} aria-hidden />{t('enroll.ratherPasskey')}</button>}
        </>
      ) : (
        <>
          <button key="passkey" className="primary big" disabled={save.isPending}><KeyRound size={22} aria-hidden />{t('enroll.passkey')}</button>
          <button type="button" className="big" onClick={() => { save.reset(); setTyping(true) }}><LockKeyhole size={20} aria-hidden />{t('enroll.password')}</button>
        </>
      )}
    </form>
  )
}
