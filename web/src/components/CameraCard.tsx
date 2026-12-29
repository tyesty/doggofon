import { Volume2, VolumeX, ZoomIn, ZoomOut } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { Camera } from '../lib/api'
import { watch } from '../lib/webrtc'
import { useZoom } from '../lib/zoom'

export function headline(c: Camera) {
  if (!c.picture && !c.sound) return { text: c.lost ? 'status.lost' : 'status.unknown', tone: 'gap' }
  if (c.heard) return { text: c.heardName, tone: 'sound' }
  if (!c.picture) return { text: 'status.blind', tone: 'gap' }
  if (c.activity === 'moving' || c.activity === 'motion') return { text: `status.${c.activity}`, tone: 'motion' }
  // Without sound Doggofon cannot know whether the dog barks, so it must not look calm.
  if (!c.sound) return { text: 'status.deaf', tone: 'gap' }
  return { text: 'status.resting', tone: 'calm' }
}

type Look = {
  id: string
  /** Lies on the picture as soon as there is one. */
  children?: ReactNode
  muted?: boolean
  /** Without it there is no button for the sound. */
  onMute?: (muted: boolean) => void
  onLive?: () => void
  /** Only the picture, for small tiles. */
  plain?: boolean
}

/** Live picture and sound of one camera; reconnects by itself. */
export function LiveVideo({ id, children, muted = true, onMute, onLive, plain }: Look) {
  const { t } = useTranslation()
  const ref = useRef<HTMLVideoElement>(null)
  const zoom = useZoom(ref)
  const [state, setState] = useState<'connecting' | 'live' | 'failed'>('connecting')
  // The frame takes the shape of the picture, so that nothing is cut off.
  const [shape, setShape] = useState('')
  useEffect(() => {
    let pc: RTCPeerConnection | undefined
    let over = false
    let timer: ReturnType<typeof setTimeout>
    const connect = async () => {
      try {
        const p = await watch(id, ref.current!)
        if (over) return p.close()
        pc = p
        p.onconnectionstatechange = () => {
          if (over || !['failed', 'disconnected'].includes(p.connectionState)) return
          p.close()
          retry()
        }
      } catch {
        if (!over) retry()
      }
    }
    const retry = () => {
      setState('failed')
      clearTimeout(timer)
      timer = setTimeout(connect, 3000)
    }
    void connect()
    return () => {
      over = true
      clearTimeout(timer)
      pc?.close()
    }
  }, [id])
  return (
    <div className="video" style={{ aspectRatio: (!plain && shape) || undefined }}>
      <video ref={ref} autoPlay playsInline muted={muted} style={plain ? undefined : zoom.style}
        onResize={(e) => setShape(`${e.currentTarget.videoWidth} / ${e.currentTarget.videoHeight}`)} onPlaying={() => { setState('live'); onLive?.() }} />
      {state !== 'live' && <span className="overlay">{t(state === 'failed' ? 'error.no_stream' : 'status.connecting')}</span>}
      {state === 'live' && !plain && (
        <>
          {children}
          <div className={`zoom ${children ? 'beside' : ''}`}>
            <button className="icon over" disabled={zoom.full} onClick={() => zoom.by(1.6)} aria-label={t('status.zoomIn')} title={t('status.zoomIn')}><ZoomIn size={20} aria-hidden /></button>
            {zoom.zoomed && <button className="icon over" onClick={() => zoom.by(1 / 1.6)} aria-label={t('status.zoomOut')} title={t('status.zoomOut')}><ZoomOut size={20} aria-hidden /></button>}
          </div>
          {onMute && (
            <button className="icon over high" onClick={() => onMute(!muted)} aria-label={t(muted ? 'status.listen' : 'status.mute')}>
              {muted ? <VolumeX size={20} aria-hidden /> : <Volume2 size={20} aria-hidden />}
            </button>
          )}
        </>
      )}
    </div>
  )
}

function Meter({ label, value, tone }: { label: string; value: number; tone: string }) {
  return (
    <div className="meter">
      <span>{label}</span>
      <div><i className={tone} style={{ transform: `scaleX(${Math.min(1, Math.max(0, value))})` }} /></div>
    </div>
  )
}

/** Shows at a glance whether a camera hears and sees anything. */
export function Meters({ camera: c }: { camera: Camera }) {
  const { t } = useTranslation()
  return (
    <div className="meters">
      <Meter label={t('status.level')} value={(c.level + 70) / 60} tone="sound" />
      <Meter label={t('status.motion')} value={Math.sqrt(c.motion / 0.15)} tone="motion" />
    </div>
  )
}
