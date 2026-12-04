import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

/** Formats a millisecond timestamp or ISO string; returns "—" when absent. */
export function formatTime(value: number | string | null | undefined) {
  if (value === null || value === undefined || value === '') return '—'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString('zh-CN', { hour12: false })
}

export function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : String(error)
}
