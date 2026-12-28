import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, type ClipSpan as Span } from '../lib/api'
import { ErrorNote, Help } from './ui'

/** How much a clip shows before and after an event. */
export function ClipSpan() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data, error } = useQuery({ queryKey: ['clip-span'], queryFn: () => api<Span>('GET', '/clip-span') })
  const set = useMutation({
    mutationFn: (v: Pick<Span, 'before' | 'after'>) => api('PUT', '/clip-span', v),
    onSettled: () => client.invalidateQueries({ queryKey: ['clip-span'] }),
  })
  if (!data) return <ErrorNote error={error} />
  const now = { before: data.before, after: data.after, ...(set.isPending ? set.variables : {}) }
  return (
    <section className="stack">
      <h2 className="row">{t('reactions.clip.title')}<Help>{t('reactions.clip.help')}</Help></h2>
      <ErrorNote error={error ?? set.error} />
      <ul className="card list">
        {(['before', 'after'] as const).map((side) => (
          <li key={side}>
            <label className="row pick">
              <span className="grow">{t(`reactions.clip.${side}`)}</span>
              <select value={now[side]} onChange={(e) => set.mutate({ ...now, [side]: Number(e.target.value) })}>
                {Array.from({ length: data.max + 1 }, (_, s) => <option key={s} value={s}>{t('reactions.clip.s', { count: s })}</option>)}
              </select>
            </label>
          </li>
        ))}
      </ul>
    </section>
  )
}
