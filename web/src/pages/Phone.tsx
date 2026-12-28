import { SwitchCamera } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'
import { reportBattery } from '../lib/battery'
import { listen, unlock } from '../lib/calls'
import { publish } from '../lib/webrtc'

/** Turns a phone or tablet into a camera. */
export default function Phone() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const video = useRef<HTMLVideoElement>(null)
  const [on, setOn] = useState(false)
  const [facing, setFacing] = useState<'environment' | 'user'>('environment')
  const [state, setState] = useState<'connecting' | 'live' | 'retry' | 'denied'>('connecting')
  const secure = !!navigator.mediaDevices?.getUserMedia

  useEffect(() => {
    if (!on) return
    let over = false
    let media: MediaStream | undefined
    let pc: RTCPeerConnection | undefined
    let lock: WakeLockSentinel | undefined
    let timer: ReturnType<typeof setTimeout>
    const stopMedia = () => media?.getTracks().forEach((track) => track.stop())
    const again = () => {
      if (over) return
      pc?.close()
      setState('retry')
      clearTimeout(timer)
      timer = setTimeout(connect, 2000)
    }
    const connect = async () => {
      try {
        // iOS ends the tracks after a call or when the page was in the background.
        if (!media || media.getTracks().some((track) => track.readyState === 'ended')) {
          stopMedia()
          media = await navigator.mediaDevices.getUserMedia({
            video: { facingMode: facing, width: { ideal: 1280 }, height: { ideal: 720 }, frameRate: { ideal: 15, max: 30 } },
            // These filters are made for speech and would remove barking.
            audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false },
          })
          if (over) return stopMedia()
          media.getTracks().forEach((track) => track.addEventListener('ended', again))
          video.current!.srcObject = media
        }
      } catch (e) {
        if (over) return
        if ((e as Error).name === 'NotAllowedError') return setState('denied')
        return again()
      }
      try {
        const p = await publish(id, media)
        if (over) return p.close()
        pc = p
        p.onconnectionstatechange = () => {
          if (pc !== p) return
          if (p.connectionState === 'connected') setState('live')
          if (['failed', 'disconnected', 'closed'].includes(p.connectionState)) again()
        }
        if (p.connectionState === 'connected') setState('live')
      } catch {
        again()
      }
    }
    const awake = async () => {
      if (document.visibilityState === 'visible') lock = await navigator.wakeLock?.request('screen').catch(() => undefined)
    }
    void awake()
    void connect()
    const quiet = listen(id)
    const silent = reportBattery(id)
    document.addEventListener('visibilitychange', awake)
    return () => {
      over = true
      quiet()
      silent()
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', awake)
      void lock?.release()
      pc?.close()
      stopMedia()
    }
  }, [on, facing, id])

  return (
    <main className="phone">
      <video ref={video} autoPlay playsInline muted hidden={!on} />
      {!on && (
        <div className="empty">
          <img className="logo" src="/logo.png" alt="" width="180" height="229" />
          <p>{t(secure ? 'phone.hint' : 'phone.insecure')}</p>
          {secure && <button className="primary big" onClick={() => { unlock(); setState('connecting'); setOn(true) }}>{t('phone.start')}</button>}
        </div>
      )}
      {on && (
        <div className="bar">
          <span role="status"><i className={`dot ${state === 'live' ? 'calm' : 'gap'}`} />{t(`phone.${state}`)}</span>
          <button className="icon" aria-label={t('phone.flip')} onClick={() => setFacing(facing === 'user' ? 'environment' : 'user')}><SwitchCamera size={22} aria-hidden /></button>
          <button onClick={() => setOn(false)}>{t('phone.stop')}</button>
        </div>
      )}
    </main>
  )
}
