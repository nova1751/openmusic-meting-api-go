/**
 * Per-request CSP nonce written by the Go server into
 * <meta property="csp-nonce">. Undefined in the Vite dev server.
 */
const value = document.querySelector<HTMLMetaElement>('meta[property="csp-nonce"]')?.nonce
export const cspNonce = value && value !== '__CSP_NONCE__' ? value : undefined
