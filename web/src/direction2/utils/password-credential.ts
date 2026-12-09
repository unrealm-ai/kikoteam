interface PasswordCredentialData {
  id: string;
  password: string;
  name?: string;
}

interface PasswordCredentialCtor {
  new (data: PasswordCredentialData): Credential;
}

/**
 * Persists a submitted username/password pair via the Credential Management API when
 * available (Chromium-based browsers in secure contexts). Browsers relying on native
 * form heuristics (Safari / iCloud Keychain, Firefox) safely no-op here and capture
 * credentials from the semantic <form> inputs and post-auth navigation transition.
 */
export async function storePasswordCredential(
  id: string,
  password: string,
  name?: string,
): Promise<void> {
  const trimmedId = id.trim();
  if (!trimmedId || !password) return;
  if (typeof window === 'undefined' || typeof navigator === 'undefined') return;
  const container = navigator.credentials;
  const Ctor = (window as unknown as { PasswordCredential?: PasswordCredentialCtor }).PasswordCredential;
  if (!container || typeof container.store !== 'function' || typeof Ctor !== 'function') return;
  try {
    const trimmedName = name?.trim();
    const credential = new Ctor(
      trimmedName
        ? { id: trimmedId, password, name: trimmedName }
        : { id: trimmedId, password },
    );
    await container.store(credential);
  } catch {
    // Ignore user dismissal or browser security policy rejections; never block auth flows.
  }
}
