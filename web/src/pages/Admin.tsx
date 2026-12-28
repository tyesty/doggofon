import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Film, HardDrive, Tag, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Push, Servers } from '../components/Push'
import { Row } from '../components/Row'
import { Confirm, ErrorNote, Help } from '../components/ui'
import { api, type Setup, type Stats } from '../lib/api'
import { megabytes } from '../lib/format'

/** Settings for everybody, only for admins. */
export default function Admin({ setup }: { setup: Setup }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const save = useMutation({
    mutationFn: (dog: unknown) => api('PUT', '/settings', { dog }),
    onSuccess: () => client.invalidateQueries({ queryKey: ['setup'] }),
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    save.mutate(new FormData(e.currentTarget).get('dog'))
  }
  return (
    <>
      <h1>{t('admin.title')}</h1>
      <form className="card stack" onSubmit={submit}>
        <div className="field">
          <span><label htmlFor="dog">{t('admin.dog')}</label><Help>{t('admin.dogHelp')}</Help></span>
          <div className="row">
            <input id="dog" name="dog" className="grow" defaultValue={setup.dog} placeholder={t('app.yourDog')} required maxLength={30} autoComplete="off" onChange={() => save.isSuccess && save.reset()} />
            <button className="primary" disabled={save.isPending}>{t(save.isSuccess ? 'admin.saved' : 'admin.save')}</button>
          </div>
        </div>
        <ErrorNote error={save.error} />
      </form>
      {setup.user && <Push />}
      {setup.servers && <Servers />}
      <Installation />
    </>
  )
}

/** What runs here and how much space it takes. */
function Installation() {
  const { t } = useTranslation()
  const { data, error } = useQuery({ queryKey: ['stats'], queryFn: () => api<Stats>('GET', '/stats') })
  if (!data) return <ErrorNote error={error} />
  return (
    <>
      <h2>{t('stats.title')}<Help>{t('stats.help')}</Help></h2>
      <ul className="card list">
        <Row icon={<Tag size={20} />} title={t('stats.version')} text={[]} value={data.version} />
        <Row icon={<Film size={20} />} title={t('stats.videos')} value={megabytes(data.bytes)}
          text={[t('stats.count', { count: data.clips }), data.keepDays > 0 ? t('stats.keep', { count: data.keepDays }) : '']} />
        {data.total > 0 && <Row icon={<HardDrive size={20} />} title={t('stats.free')} text={[t('stats.total', { size: megabytes(data.total) })]} value={megabytes(data.free)} />}
      </ul>
      <Clear />
    </>
  )
}

/** Deletes all recordings; everything that was set up stays. */
function Clear() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [asking, setAsking] = useState(false)
  const clear = useMutation({ mutationFn: () => api('DELETE', '/sessions'), onSuccess: () => client.invalidateQueries(), onSettled: () => setAsking(false) })
  return (
    <>
      <ErrorNote error={clear.error} />
      {clear.isSuccess && <p className="notice" role="status">{t('clear.done')}</p>}
      <button onClick={() => { clear.reset(); setAsking(true) }}><Trash2 size={18} aria-hidden />{t('clear.button')}</button>
      {asking && <Confirm title={t('clear.title')} text={t('clear.text')} action={t('clear.action')} busy={clear.isPending} onConfirm={() => clear.mutate()} onClose={() => setAsking(false)} />}
    </>
  )
}
