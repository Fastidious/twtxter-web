import { api } from "./client";
import type { Passkey, PasskeyOptions, Session } from "./types.gen";

/**
 * Passkeys through the browser's WebAuthn API. The pod's options and the
 * browser's answers carry binary fields; on the wire they're base64url.
 */

export const passkeysHere = (podOffers: boolean | undefined) => !!podOffers && typeof window.PublicKeyCredential === "function";

const buf = (s: string): ArrayBuffer => {
  const bin = atob(s.replace(/-/g, "+").replace(/_/g, "/"));
  const out = new Uint8Array(new ArrayBuffer(bin.length));
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out.buffer;
};

const b64 = (b: ArrayBuffer | null | undefined): string | undefined => {
  if (!b) return undefined;
  let s = "";
  for (const x of new Uint8Array(b)) s += String.fromCharCode(x);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
};

type Descriptor = { id: string; type: "public-key"; transports?: AuthenticatorTransport[] };
type JSONCreation = Omit<PublicKeyCredentialCreationOptions, "challenge" | "user" | "excludeCredentials"> & {
  challenge: string;
  user: Omit<PublicKeyCredentialUserEntity, "id"> & { id: string };
  excludeCredentials?: Descriptor[];
};
type JSONRequest = Omit<PublicKeyCredentialRequestOptions, "challenge" | "allowCredentials"> & {
  challenge: string;
  allowCredentials?: Descriptor[];
};

const descriptors = (ds?: Descriptor[]) => ds?.map((d) => ({ ...d, id: buf(d.id) }));

function creationOptions(o: unknown): PublicKeyCredentialCreationOptions {
  const pk = (o as { publicKey: JSONCreation }).publicKey;
  return {
    ...pk,
    challenge: buf(pk.challenge),
    user: { ...pk.user, id: buf(pk.user.id) },
    excludeCredentials: descriptors(pk.excludeCredentials),
  };
}

function requestOptions(o: unknown): PublicKeyCredentialRequestOptions {
  const pk = (o as { publicKey: JSONRequest }).publicKey;
  return { ...pk, challenge: buf(pk.challenge), allowCredentials: descriptors(pk.allowCredentials) };
}

function credentialJSON(c: PublicKeyCredential) {
  // Made (create) or signed (get): told apart by what each carries.
  const made = c.response as AuthenticatorAttestationResponse;
  const signed = c.response as AuthenticatorAssertionResponse;
  return {
    id: c.id,
    rawId: b64(c.rawId),
    type: c.type,
    authenticatorAttachment: c.authenticatorAttachment ?? undefined,
    clientExtensionResults: c.getClientExtensionResults(),
    response:
      "attestationObject" in c.response
        ? { clientDataJSON: b64(made.clientDataJSON), attestationObject: b64(made.attestationObject), transports: made.getTransports?.() }
        : {
            clientDataJSON: b64(signed.clientDataJSON),
            authenticatorData: b64(signed.authenticatorData),
            signature: b64(signed.signature),
            userHandle: b64(signed.userHandle),
          },
  };
}

/** The browser and system, as a passkey's name when its provider isn't known. */
function deviceName(): string {
  const ua = navigator.userAgent;
  const browser = /Edg\//.test(ua)
    ? "Edge"
    : /Firefox\//.test(ua)
      ? "Firefox"
      : /Chrome\//.test(ua)
        ? "Chrome"
        : /Safari\//.test(ua)
          ? "Safari"
          : "Browser";
  const system = /iPhone/.test(ua)
    ? "iPhone"
    : /iPad/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1)
      ? "iPad"
      : /Android/.test(ua)
        ? "Android"
        : /Mac OS X|Macintosh/.test(ua)
          ? "Mac"
          : /Windows/.test(ua)
            ? "Windows"
            : /Linux/.test(ua)
              ? "Linux"
              : "";
  return system ? `${browser} on ${system}` : browser;
}

export const passkeysQuery = () => ({ queryKey: ["passkeys"], queryFn: () => api<Passkey[]>("/api/passkeys") });

/** Makes a passkey on this device and adds it to the account. */
export async function addPasskey(): Promise<Passkey> {
  const { ceremony, options } = await api<PasskeyOptions>("/api/passkeys/register", { method: "POST" });
  const c = (await navigator.credentials.create({ publicKey: creationOptions(options) })) as PublicKeyCredential | null;
  if (!c) throw new DOMException("No passkey", "NotAllowedError");
  return api<Passkey>("/api/passkeys", { method: "POST", json: { ceremony, name: deviceName(), credential: credentialJSON(c) } });
}

export const removePasskey = (id: number) => api<void>(`/api/passkeys/${id}`, { method: "DELETE" });

/**
 * Signs in with a passkey: chosen in the browser's own dialog, or with
 * conditional, from the nick field's autofill, waiting until one is.
 */
export async function passkeySignIn(opts: { conditional?: boolean; signal?: AbortSignal } = {}): Promise<Session> {
  const { ceremony, options } = await api<PasskeyOptions>("/api/passkeys/login", { method: "POST" });
  const c = (await navigator.credentials.get({
    publicKey: requestOptions(options),
    mediation: opts.conditional ? "conditional" : undefined,
    signal: opts.signal,
  })) as PublicKeyCredential | null;
  if (!c) throw new DOMException("No passkey", "NotAllowedError");
  return api<Session>("/api/passkeys/login/finish", { method: "POST", json: { ceremony, credential: credentialJSON(c) } });
}

/** The person closed the browser's dialog, or another one replaced it. */
export const cancelled = (e: unknown) => e instanceof DOMException && (e.name === "NotAllowedError" || e.name === "AbortError");
