import { createContext, useContext } from 'react'

export interface ConfirmOptions {
  title: string
  description?: string
  action?: string
}

export type Confirm = (options: ConfirmOptions) => Promise<boolean>

export const ConfirmContext = createContext<Confirm>(async () => false)

/** Promise-based confirmation for destructive actions; needs ConfirmProvider. */
export const useConfirm = () => useContext(ConfirmContext)
