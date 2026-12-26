import { Component, type ErrorInfo, type ReactNode } from 'react'
import { AlertOctagon, Check, Copy, Home, RotateCw } from 'lucide-react'
import { Button } from '@/components/design-system'
import { collectClientEnv, getErrorSessionId, getRecentBreadcrumbs, reportClientError } from '@/lib/errorReporter'

interface Props {
  children: ReactNode
}

interface State {
  hasError: boolean
  error: Error | null
  componentStack: string
  copied: boolean
  occurredAt: string
}

export default class GlobalErrorBoundary extends Component<Props, State> {
  state: State = {
    hasError: false,
    error: null,
    componentStack: '',
    copied: false,
    occurredAt: '',
  }

  static getDerivedStateFromError(error: Error): Partial<State> {
    return {
      hasError: true,
      error,
      occurredAt: new Date().toISOString(),
    }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    const componentStack = info.componentStack || ''
    this.setState({ componentStack })
    reportClientError({
      source: 'frontend',
      category: 'ui',
      level: 'fatal',
      error_code: error.name || 'REACT_RENDER_CRASH',
      title: `页面渲染崩溃: ${error.message || '未知组件异常'}`,
      message: error.message || String(error),
      stack_trace: error.stack || '',
      component_stack: componentStack,
      context: {
        react_error_boundary: true,
      },
    })
  }

  private handleCopyDiagnostic = async () => {
    const { error, componentStack, occurredAt } = this.state
    const report = [
      '# Nowen Video 页面崩溃诊断信息',
      `- 时间: ${occurredAt}`,
      `- 会话: ${getErrorSessionId()}`,
      `- 页面: ${window.location.href}`,
      `- 错误: ${error?.name || 'Error'}: ${error?.message || ''}`,
      '',
      '## Stack Trace',
      '```',
      error?.stack || '(无)',
      '```',
      '',
      '## Component Stack',
      '```',
      componentStack || '(无)',
      '```',
      '',
      '## Client Env',
      '```json',
      JSON.stringify(collectClientEnv(), null, 2),
      '```',
      '',
      '## Recent Breadcrumbs',
      '```json',
      JSON.stringify(getRecentBreadcrumbs().slice(-15), null, 2),
      '```',
    ].join('\n')

    try {
      await navigator.clipboard.writeText(report)
      this.setState({ copied: true })
      window.setTimeout(() => this.setState({ copied: false }), 2500)
    } catch {
      /* ignore */
    }
  }

  private handleReload = () => {
    window.location.reload()
  }

  private handleGoHome = () => {
    this.setState({ hasError: false, error: null, componentStack: '' })
    window.location.assign('/')
  }

  render() {
    if (!this.state.hasError) {
      return this.props.children
    }

    const { error, componentStack, copied, occurredAt } = this.state

    return (
      <div className="flex min-h-dvh items-center justify-center bg-[var(--nv-bg-canvas)] p-6 text-[var(--nv-text-primary)]">
        <div className="nv-admin-panel w-full max-w-2xl">
          <div className="nv-admin-panel-header">
            <div className="flex items-start gap-3">
              <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-[var(--nv-radius-control)] bg-[color-mix(in_srgb,var(--nv-status-danger)_12%,transparent)] text-[var(--nv-status-danger)]">
                <AlertOctagon size={20} aria-hidden="true" />
              </div>
              <div className="min-w-0">
                <h1 className="text-base font-semibold text-[var(--nv-text-primary)]">页面遇到未预期的渲染异常</h1>
                <p className="mt-1 text-xs leading-5 text-[var(--nv-text-tertiary)]">
                  完整报错现场与操作轨迹已自动上报至服务端「设置 → 报错日志」，管理员可直接定位原因。
                </p>
              </div>
            </div>
          </div>

          <div className="nv-admin-panel-body space-y-4">
            <div className="rounded-[var(--nv-radius-control)] border border-[color-mix(in_srgb,var(--nv-status-danger)_24%,var(--nv-border-subtle))] bg-[var(--nv-bg-surface-soft)] p-3.5 text-xs">
              <div className="font-semibold text-[var(--nv-status-danger)]">
                {error?.name || 'Error'}: {error?.message || '未知错误'}
              </div>
              <div className="mt-1 text-[var(--nv-text-tertiary)]">
                发生时间：{occurredAt} · 会话：{getErrorSessionId()}
              </div>
            </div>

            {(error?.stack || componentStack) && (
              <details className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-3 text-xs">
                <summary className="cursor-pointer font-medium text-[var(--nv-text-secondary)]">
                  展开错误堆栈详情
                </summary>
                <pre className="mt-2 max-h-56 overflow-auto whitespace-pre-wrap break-all font-mono text-[11px] leading-5 text-[var(--nv-text-tertiary)]">
                  {error?.stack || ''}
                  {componentStack ? `\n\n--- React Component Stack ---${componentStack}` : ''}
                </pre>
              </details>
            )}

            <div className="flex flex-wrap items-center gap-2.5 pt-1">
              <Button variant="primary" size="sm" onClick={this.handleReload}>
                <RotateCw size={14} />
                重新加载页面
              </Button>
              <Button variant="secondary" size="sm" onClick={this.handleGoHome}>
                <Home size={14} />
                返回首页
              </Button>
              <Button variant="ghost" size="sm" onClick={this.handleCopyDiagnostic}>
                {copied ? <Check size={14} /> : <Copy size={14} />}
                {copied ? '已复制诊断报告' : '复制诊断信息'}
              </Button>
            </div>
          </div>
        </div>
      </div>
    )
  }
}
