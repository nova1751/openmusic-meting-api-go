import { CircleAlertIcon } from 'lucide-react'
import { Component, type ErrorInfo, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'

function isChunkLoadError(error: unknown): boolean {
  if (!(error instanceof Error)) return false
  if (error.name === 'ChunkLoadError') return true
  return /Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module|Loading chunk/i.test(
    error.message,
  )
}

interface ErrorBoundaryProps {
  children: ReactNode
  fullScreen?: boolean
  resetKey?: string
  onReload?: () => void
}

interface ErrorBoundaryState {
  error: unknown
}

/**
 * Catches unexpected render and lazy-chunk errors so a single broken panel or
 * a stale bundle after a server upgrade shows a recoverable fallback instead
 * of a blank screen.
 */
export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
  state: ErrorBoundaryState = { error: null }

  static getDerivedStateFromError(error: unknown): ErrorBoundaryState {
    return { error }
  }

  componentDidCatch(error: unknown, info: ErrorInfo) {
    console.error('admin UI error', error, info.componentStack)
  }

  componentDidUpdate(prevProps: ErrorBoundaryProps) {
    if (prevProps.resetKey !== this.props.resetKey && this.state.error !== null) {
      this.setState({ error: null })
    }
  }

  private retry = () => {
    this.setState({ error: null })
  }

  private reload = () => {
    if (this.props.onReload) {
      this.props.onReload()
      return
    }
    window.location.reload()
  }

  render() {
    const { error } = this.state
    if (error === null) return this.props.children

    const chunkError = isChunkLoadError(error)
    const content = (
      <Empty className={this.props.fullScreen ? 'max-w-md border' : 'border'}>
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <CircleAlertIcon className="text-destructive" />
          </EmptyMedia>
          <EmptyTitle>{chunkError ? '页面资源已更新' : '页面出现异常'}</EmptyTitle>
          <EmptyDescription>
            {chunkError
              ? '服务端可能刚刚升级，请刷新页面以加载最新版本。'
              : '发生未预期的界面错误，请重试或刷新页面。'}
          </EmptyDescription>
        </EmptyHeader>
        <EmptyContent>
          <div className="flex items-center gap-2">
            {chunkError ? (
              <Button variant="outline" size="sm" onClick={this.reload}>刷新页面</Button>
            ) : (
              <>
                <Button variant="outline" size="sm" onClick={this.retry}>重试</Button>
                <Button variant="ghost" size="sm" onClick={this.reload}>刷新页面</Button>
              </>
            )}
          </div>
        </EmptyContent>
      </Empty>
    )

    if (this.props.fullScreen) {
      return <div className="flex min-h-svh items-center justify-center p-4">{content}</div>
    }
    return content
  }
}
