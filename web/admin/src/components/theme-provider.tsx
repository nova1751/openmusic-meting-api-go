import { ThemeProvider as NextThemesProvider } from 'next-themes'
import type { ReactNode } from 'react'
import { cspNonce } from '@/lib/nonce'

/** Class-based dark mode, defaulting to the operating system preference. */
export function ThemeProvider({ children }: { children: ReactNode }) {
  return (
    <NextThemesProvider
      attribute="class"
      defaultTheme="system"
      enableSystem
      disableTransitionOnChange
      storageKey="openmusic-admin-theme"
      nonce={cspNonce}
    >
      {children}
    </NextThemesProvider>
  )
}
