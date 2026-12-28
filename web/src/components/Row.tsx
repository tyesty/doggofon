import type { ReactNode } from 'react'

/** One fact in a list: what it is, more about it, and its value. */
export function Row({ icon, title, text, value }: { icon: ReactNode; title: string; text: string[]; value: string }) {
  return (
    <li className="row">
      <span className="quiet" aria-hidden>{icon}</span>
      <span className="grow"><strong>{title}</strong><span className="quiet">{text.filter(Boolean).join(', ')}</span></span>
      <strong>{value}</strong>
    </li>
  )
}
