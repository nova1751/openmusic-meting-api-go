import '@/lib/zod-config'
import { setNonce } from 'get-nonce'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from '@/app'
import '@/index.css'
import { cspNonce } from '@/lib/nonce'

// Radix injects <style> tags for scroll locking; the server's CSP only admits
// them with the per-request nonce.
if (cspNonce) setNonce(cspNonce)

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
