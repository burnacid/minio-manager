// Converts between the server's JSON WebAuthn options/responses (base64url
// strings) and the browser's ArrayBuffer-based API. Written out by hand so it
// also works in browsers without PublicKeyCredential.parse*FromJSON, and so the
// PRF extension values are always converted.

import { api } from './api';

export const passkeysSupported = () => typeof window !== 'undefined' && !!window.PublicKeyCredential && !!navigator.credentials;

function fromB64(s: string): ArrayBuffer {
  const b = atob(s.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((s.length + 3) % 4));
  const out = new Uint8Array(b.length);
  for (let i = 0; i < b.length; i++) out[i] = b.charCodeAt(i);
  return out.buffer;
}

function toB64(buf: ArrayBuffer | ArrayBufferView | null | undefined): string | undefined {
  if (!buf) return undefined;
  const bytes = buf instanceof ArrayBuffer ? new Uint8Array(buf) : new Uint8Array(buf.buffer, buf.byteOffset, buf.byteLength);
  let s = '';
  for (const b of bytes) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

type JSONDesc = { id: string; type: string; transports?: string[] };
type JSONExt = { prf?: { eval?: { first: string; second?: string } } } & Record<string, unknown>;

function convExtensions(ext?: JSONExt): AuthenticationExtensionsClientInputs | undefined {
  if (!ext) return undefined;
  const out: Record<string, unknown> = { ...ext };
  if (ext.prf) {
    out.prf = ext.prf.eval
      ? { eval: { first: fromB64(ext.prf.eval.first), ...(ext.prf.eval.second ? { second: fromB64(ext.prf.eval.second) } : {}) } }
      : {};
  }
  return out as AuthenticationExtensionsClientInputs;
}

const convDesc = (d: JSONDesc): PublicKeyCredentialDescriptor => ({
  id: fromB64(d.id),
  type: 'public-key',
  transports: d.transports as AuthenticatorTransport[] | undefined,
});

function extOutputs(cred: PublicKeyCredential) {
  const r = cred.getClientExtensionResults() as Record<string, unknown> & {
    prf?: { enabled?: boolean; results?: { first?: ArrayBuffer; second?: ArrayBuffer } };
  };
  const out: Record<string, unknown> = {};
  if (r.credProps) out.credProps = r.credProps;
  if (r.prf) {
    const prf: Record<string, unknown> = {};
    if (r.prf.enabled !== undefined) prf.enabled = r.prf.enabled;
    if (r.prf.results?.first) prf.results = { first: toB64(r.prf.results.first), ...(r.prf.results.second ? { second: toB64(r.prf.results.second) } : {}) };
    out.prf = prf;
  }
  return out;
}

/* eslint-disable @typescript-eslint/no-explicit-any */
async function create(options: any): Promise<unknown> {
  const pk = options.publicKey;
  const cred = (await navigator.credentials.create({
    publicKey: {
      ...pk,
      challenge: fromB64(pk.challenge),
      user: { ...pk.user, id: fromB64(pk.user.id) },
      excludeCredentials: (pk.excludeCredentials ?? []).map(convDesc),
      extensions: convExtensions(pk.extensions),
    },
  })) as PublicKeyCredential | null;
  if (!cred) throw new Error('No passkey was created.');
  const res = cred.response as AuthenticatorAttestationResponse;
  return {
    id: cred.id,
    rawId: toB64(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    response: {
      clientDataJSON: toB64(res.clientDataJSON),
      attestationObject: toB64(res.attestationObject),
      transports: res.getTransports?.() ?? [],
    },
    clientExtensionResults: extOutputs(cred),
  };
}

async function get(options: any): Promise<unknown> {
  const pk = options.publicKey;
  const cred = (await navigator.credentials.get({
    publicKey: {
      ...pk,
      challenge: fromB64(pk.challenge),
      allowCredentials: (pk.allowCredentials ?? []).map(convDesc),
      extensions: convExtensions(pk.extensions),
    },
  })) as PublicKeyCredential | null;
  if (!cred) throw new Error('No passkey was selected.');
  const res = cred.response as AuthenticatorAssertionResponse;
  return {
    id: cred.id,
    rawId: toB64(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    response: {
      clientDataJSON: toB64(res.clientDataJSON),
      authenticatorData: toB64(res.authenticatorData),
      signature: toB64(res.signature),
      userHandle: toB64(res.userHandle),
    },
    clientExtensionResults: extOutputs(cred),
  };
}
/* eslint-enable @typescript-eslint/no-explicit-any */

/** Friendlier messages for the browser's WebAuthn errors. */
export function passkeyError(e: unknown): Error {
  const err = e as DOMException;
  if (err?.name === 'NotAllowedError') return new Error('The passkey request was cancelled or timed out.');
  if (err?.name === 'InvalidStateError') return new Error('This passkey is already registered for your account.');
  if (err?.name === 'SecurityError') return new Error('Passkeys need HTTPS (or localhost) and a matching site address.');
  return e instanceof Error ? e : new Error(String(e));
}

type Begin = { ceremony: string; options: unknown };

/** Runs begin → browser → finish for an assertion (sign-in) ceremony. */
export async function assertWith<T>(beginUrl: string, finishUrl: string, extra: Record<string, unknown> = {}): Promise<T> {
  const b = await api.post<Begin>(beginUrl);
  let credential: unknown;
  try {
    credential = await get(b.options);
  } catch (e) {
    throw passkeyError(e);
  }
  return api.post<T>(finishUrl, { ceremony: b.ceremony, credential, ...extra });
}

/** Runs begin → browser → finish for a registration ceremony. */
export async function registerWith<T>(beginUrl: string, finishUrl: string, extra: Record<string, unknown> = {}): Promise<T> {
  const b = await api.post<Begin>(beginUrl);
  let credential: unknown;
  try {
    credential = await create(b.options);
  } catch (e) {
    throw passkeyError(e);
  }
  return api.post<T>(finishUrl, { ceremony: b.ceremony, credential, ...extra });
}

/** A reasonable default name for a new passkey, based on the device. */
export function defaultPasskeyName(): string {
  const ua = navigator.userAgent;
  const os = /iPhone|iPad/.test(ua) ? 'iPhone/iPad' : /Android/.test(ua) ? 'Android' : /Mac/.test(ua) ? 'Mac' : /Windows/.test(ua) ? 'Windows' : /Linux/.test(ua) ? 'Linux' : 'Device';
  const br = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : '';
  return br ? `${br} on ${os}` : os;
}
