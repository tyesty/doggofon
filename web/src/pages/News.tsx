import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ErrorNote } from '../components/ui'
import { api, type Release } from '../lib/api'

/** What people notice in each version; the server words it. */
export default function News() {
  const { t, i18n } = useTranslation()
  const { data, error } = useQuery({ queryKey: ['news', i18n.language], queryFn: () => api<Release[]>('GET', '/news') })
  return (
    <>
      <h1>{t('news.title')}</h1>
      <ErrorNote error={error} />
      {data?.map((r) => (
        <section key={r.version} className="card news">
          <h2>{t('settings.version', { version: r.version })}</h2>
          <p className="quiet"><time dateTime={r.date}>{new Date(r.date + 'T12:00').toLocaleDateString(i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })}</time></p>
          <ul>{r.items.map((item) => <li key={item}>{item}</li>)}</ul>
        </section>
      ))}
    </>
  )
}
