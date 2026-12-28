import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Fragment } from 'react'
import { ClipSpan } from '../components/ClipSpan'
import { Soothing } from '../components/Soothing'
import { ErrorNote, Help } from '../components/ui'
import { api, type Reaction } from '../lib/api'

/** What Doggofon does when it notices something. The kinds and choices come from the server. */
export default function Reactions() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data, error } = useQuery({ queryKey: ['reactions'], queryFn: () => api<Reaction[]>('GET', '/reactions') })
  const set = useMutation({
    mutationFn: (v: { kind: string; value: string }) => api('PUT', `/reactions/${v.kind}`, { value: v.value }),
    onSettled: () => client.invalidateQueries({ queryKey: ['reactions'] }),
  })
  const shown = (r: Reaction) => (set.isPending && set.variables.kind === r.kind ? set.variables.value : r.value)
  return (
    <>
      <h1 className="row">{t('reactions.title')}<Help>{t('reactions.help')}</Help></h1>
      <ErrorNote error={error ?? set.error} />
      {[...new Set(data?.map((r) => r.group))].map((group) => (
        <Fragment key={group}>
        {group === 'other' && <ClipSpan /> /* above the long list, where it is found */}
        <section className="stack">
          <h2 className="row">{t(`reactions.group.${group}`)}<Help>{t(`reactions.groupHelp.${group}`)}</Help></h2>
          <ul className="card list">
            {data?.filter((r) => r.group === group).map((r) => (
              <li key={r.kind}>
                <label className="row pick">
                  <span className="grow">{r.name}</span>
                  <select value={shown(r)} onChange={(e) => set.mutate({ kind: r.kind, value: e.target.value })}>
                    {r.choices.map((c) => <option key={c} value={c}>{t(`reactions.${c}`)}</option>)}
                  </select>
                </label>
              </li>
            ))}
          </ul>
        </section>
        </Fragment>
      ))}
      <Soothing />
    </>
  )
}
