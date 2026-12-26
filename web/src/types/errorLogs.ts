export type ErrorLogLevel = 'fatal' | 'error' | 'warn'
export type ErrorLogSource = 'backend' | 'http' | 'frontend' | 'player' | 'database' | 'panic'
export type ErrorLogStatus = 'open' | 'acknowledged' | 'resolved' | 'ignored'

export interface ErrorBreadcrumb {
  timestamp: string
  type: 'navigation' | 'ui.click' | 'http' | 'player' | 'console' | 'network' | 'custom'
  category: string
  message: string
  level?: 'info' | 'warn' | 'error'
  data?: Record<string, unknown>
}

export interface ErrorLogItem {
  id: string
  fingerprint: string
  source: ErrorLogSource
  category: string
  level: ErrorLogLevel
  error_code: string
  title: string
  message: string
  stack_trace: string
  component_stack: string
  caller: string
  function_name: string
  request_id: string
  session_id: string
  method: string
  path: string
  route: string
  query: string
  status_code: number
  latency_ms: number
  request_headers: string
  request_body: string
  response_body: string
  user_id: string
  username: string
  user_role: string
  client_ip: string
  user_agent: string
  client_platform: string
  app_version: string
  page_url: string
  media_id: string
  media_title: string
  library_id: string
  context_json: string
  breadcrumbs_json: string
  client_env_json: string
  server_env_json: string
  occurrence_count: number
  status: ErrorLogStatus
  note: string
  resolved_by: string
  resolved_at: string | null
  first_seen_at: string
  last_seen_at: string
  created_at: string
}

export interface ErrorLogGroup {
  fingerprint: string
  event_count: number
  total_occurrences: number
  affected_users: number
  open_count: number
  first_seen_at: string
  last_seen_at: string
  latest: ErrorLogItem
}

export interface ErrorLogTimeBucket {
  hour: string
  total: number
  fatal: number
  error: number
  warn: number
}

export interface ErrorLogCategoryCount {
  category: string
  count: number
}

export interface ErrorLogStats {
  total: number
  total_occurrences: number
  last_24h: number
  today_count: number
  open_issues: number
  open_events: number
  fatal_last_24h: number
  error_last_24h: number
  warn_last_24h: number
  client_last_24h: number
  server_last_24h: number
  level_counts: Record<string, number>
  source_counts: Record<string, number>
  status_counts: Record<string, number>
  top_categories: ErrorLogCategoryCount[]
  hourly_trend: ErrorLogTimeBucket[]
  top_issues: ErrorLogGroup[]
}

export interface ErrorLogDetail {
  log: ErrorLogItem
  related_by_request: ErrorLogItem[]
  recent_by_fingerprint: ErrorLogItem[]
}

export interface ErrorLogListParams {
  page?: number
  size?: number
  level?: string
  source?: string
  category?: string
  status?: string
  keyword?: string
  user?: string
  request_id?: string
  fingerprint?: string
  media_id?: string
  status_code?: number
  hours?: number
  sort?: 'latest' | 'occurrences' | 'oldest'
}
