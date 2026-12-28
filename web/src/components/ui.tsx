import { CircleHelp, Ellipsis } from 'lucide-react'
import { useEffect, useId, useRef, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

export function Dialog({ title, wide, onClose, children }: { title: string; wide?: boolean; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  const id = useId()
  useEffect(() => {
    const d = ref.current
    if (d && !d.open) d.showModal()
  }, [])
  return (
    <dialog ref={ref} className={wide ? 'wide' : undefined} aria-labelledby={id} onClose={onClose} onClick={(e) => e.target === ref.current && ref.current.close()}>
      <div className="dialog">
        <h2 id={id}>{title}</h2>
        {children}
      </div>
    </dialog>
  )
}

export function Confirm(p: { title: string; text: string; action: string; busy?: boolean; onConfirm: () => void; onClose: () => void }) {
  const { t } = useTranslation()
  return (
    <Dialog title={p.title} onClose={p.onClose}>
      <p>{p.text}</p>
      <div className="actions">
        <button onClick={p.onClose}>{t('cameras.cancel')}</button>
        <button className="danger" disabled={p.busy} onClick={p.onConfirm}>{p.action}</button>
      </div>
    </Dialog>
  )
}

/** Explanations stay behind a question mark. */
export function Help({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const id = useId()
  return (
    <span className="help">
      <button type="button" className="icon" popoverTarget={id} aria-label={t('help')} style={{ anchorName: `--h${id.replace(/\W/g, '')}` } as React.CSSProperties}>
        <CircleHelp size={17} aria-hidden />
      </button>
      <span id={id} popover="auto" className="popover" style={{ positionAnchor: `--h${id.replace(/\W/g, '')}` } as React.CSSProperties}>{children}</span>
    </span>
  )
}

/** Actions that are needed now and then. A click on one closes the menu. */
export function More({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const id = useId()
  const ref = useRef<HTMLSpanElement>(null)
  const anchor = `--m${id.replace(/\W/g, '')}`
  return (
    <>
      <button type="button" className="icon" popoverTarget={id} aria-label={t('more')} title={t('more')} style={{ anchorName: anchor } as React.CSSProperties}><Ellipsis size={22} aria-hidden /></button>
      <span ref={ref} id={id} popover="auto" className="popover menu" style={{ positionAnchor: anchor } as React.CSSProperties} onClick={() => ref.current?.hidePopover()}>{children}</span>
    </>
  )
}

export function ErrorNote({ error }: { error: Error | null }) {
  const { t, i18n } = useTranslation()
  if (!error) return null
  const key = `error.${error.message}`
  return <p className="notice bad" role="alert">{i18n.exists(key) ? t(key) : t('error.internal')}</p>
}
