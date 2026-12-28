/** From another network both ends need help to find each other; the server knows who gives it. */
async function connection(id: string) {
  const r = await fetch(`/api/cameras/${id}/ice`).catch(() => undefined)
  return new RTCPeerConnection(r?.ok ? ((await r.json()) as RTCConfiguration) : undefined)
}

async function negotiate(pc: RTCPeerConnection, url: string) {
  await pc.setLocalDescription(await pc.createOffer())
  // All addresses go into one offer; that takes a moment only.
  if (pc.iceGatheringState !== 'complete')
    await new Promise<void>((done) => {
      const t = setTimeout(done, 2500)
      pc.addEventListener('icegatheringstatechange', () => {
        if (pc.iceGatheringState === 'complete') {
          clearTimeout(t)
          done()
        }
      })
    })
  const r = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/sdp' }, body: pc.localDescription!.sdp })
  if (!r.ok) throw new Error('no_stream')
  await pc.setRemoteDescription({ type: 'answer', sdp: await r.text() })
}

export async function watch(id: string, video: HTMLVideoElement): Promise<RTCPeerConnection> {
  const pc = await connection(id)
  const stream = new MediaStream()
  video.srcObject = stream
  pc.ontrack = (e) => stream.addTrack(e.track)
  pc.addTransceiver('video', { direction: 'recvonly' })
  pc.addTransceiver('audio', { direction: 'recvonly' })
  try {
    await negotiate(pc, `/api/cameras/${id}/watch`)
  } catch (e) {
    pc.close()
    throw e
  }
  return pc
}

export async function publish(id: string, media: MediaStream): Promise<RTCPeerConnection> {
  const pc = await connection(id)
  for (const track of media.getTracks()) {
    const tr = pc.addTransceiver(track, { direction: 'sendonly', streams: [media] })
    // H.264 plays everywhere, also in the live view on an iPhone.
    const codecs = track.kind === 'video' ? RTCRtpSender.getCapabilities('video')?.codecs : undefined
    if (codecs) {
      const h264 = codecs.filter((c) => c.mimeType === 'video/H264')
      if (h264.length) tr.setCodecPreferences([...h264, ...codecs.filter((c) => c.mimeType !== 'video/H264')])
    }
  }
  try {
    await negotiate(pc, `/api/cameras/${id}/publish`)
  } catch (e) {
    pc.close()
    throw e
  }
  return pc
}
