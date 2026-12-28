import { useMutation } from '@tanstack/react-query'
import { Cookie } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Camera } from '../lib/api'
import { Dialog, ErrorNote } from './ui'

/** Gives the dog a treat, after asking: it cannot be taken back. */
export function Treat({ camera, dog }: { camera: Camera; dog: string }) {
  const { t } = useTranslation()
  const [asking, setAsking] = useState(false)
  // A second click may come before the button is drawn as busy.
  const busy = useRef(false)
  const treat = useMutation({
    mutationFn: () => api('POST', `/cameras/${camera.id}/treat`),
    // Never by itself: two treats for one press would be worse than none.
    retry: false,
    onSettled: () => { busy.current = false; setAsking(false) },
  })
  const give = () => {
    if (busy.current) return
    busy.current = true
    treat.mutate()
  }
  return (
    <>
      <div className="chips">
        <button className="chip" onClick={() => { treat.reset(); setAsking(true) }}><Cookie size={18} aria-hidden />{t('treat.button')}</button>
      </div>
      {treat.isSuccess && <p className="quiet" role="status">{t('treat.thrown')}</p>}
      <ErrorNote error={treat.error} />
      {asking && (
        <Dialog title={t('treat.title')} onClose={() => setAsking(false)}>
          <p>{t('treat.text', { camera: camera.name, dog })}</p>
          <div className="actions">
            <button onClick={() => setAsking(false)}>{t('cameras.cancel')}</button>
            <button className="primary" disabled={treat.isPending} onClick={give}>{t('treat.button')}</button>
          </div>
        </Dialog>
      )}
    </>
  )
}
