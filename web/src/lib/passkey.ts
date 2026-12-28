import { api, ApiError } from './api'

/** Where a sign-in leads: a page, or the app that opened this window. */
export type Target = { next?: string; challenge?: string; device?: string }
/** What entitles somebody to a new way to sign in. Empty for one's own account. */
export type Claim = { code?: string; invite?: string; name?: string }
type Begun<T> = { id: string; options: T }

/** Old browsers lack the conversion; people sign in with a password there. */
export const canPasskey = () => typeof PublicKeyCredential !== 'undefined' && 'parseCreationOptionsFromJSON' in PublicKeyCredential

async function ask(run: () => Promise<Credential | null>) {
  try {
    const c = await run()
    if (c) return (c as PublicKeyCredential).toJSON()
  } catch (e) {
    if (e instanceof DOMException && e.name === 'InvalidStateError') throw new ApiError('passkey_known')
  }
  // Closing the dialog looks the same as every other reason.
  throw new ApiError('passkey_cancelled')
}

export async function createPasskey(claim: Claim, target: Target = {}) {
  const { id, options } = await api<Begun<PublicKeyCredentialCreationOptionsJSON>>('POST', '/auth/enroll/begin', claim)
  const credential = await ask(() => navigator.credentials.create({ publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options) }))
  return api<{ next: string }>('POST', '/auth/enroll/finish', { id, credential, ...target })
}

export async function signInWithPasskey(target: Target) {
  const { id, options } = await api<Begun<PublicKeyCredentialRequestOptionsJSON>>('POST', '/auth/passkey/begin', {})
  const credential = await ask(() => navigator.credentials.get({ publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options) }))
  return api<{ next: string }>('POST', '/auth/passkey/finish', { id, credential, ...target })
}
