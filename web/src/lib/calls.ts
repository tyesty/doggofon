let player: HTMLAudioElement | undefined

/** Browsers only play sound by themselves after a tap; call this in one. */
export function unlock() {
  player ??= new Audio()
  player.play().catch(() => undefined)
}

/** Plays what Doggofon sends to this camera, until the returned function is called. */
export function listen(camera: string): () => void {
  const source = new EventSource(`/api/cameras/${camera}/calls`)
  source.onmessage = (m) => {
    player ??= new Audio()
    player.src = `/api/cameras/${camera}/voices/${JSON.parse(m.data).voice}`
    player.play().catch(() => undefined)
  }
  return () => {
    source.close()
    player?.pause()
  }
}
