import api, { getResolvedApiBaseURL } from './client'
import { useAuthStore } from '@/stores/auth'
import type { AdultMetadata } from './adultScraper'

export interface JavSourceDescriptor {
  id: string
  name: string
  supported_code_types: string[]
  supported_fields: string[]
  supports_actor_lookup: boolean
  requires_cookie: boolean
  enabled: boolean
  circuit_open: boolean
  default_url: string
  active_url: string
  status: 'ready' | 'disabled' | 'circuit_open' | 'unconfigured'
}

export interface JavConfigData {
  enabled: boolean
  enable_javbus: boolean
  javbus_url: string
  enable_javdb: boolean
  javdb_url: string
  enable_fanza: boolean
  fanza_url: string
  enable_mgstage: boolean
  mgstage_url: string
  enable_fc2hub: boolean
  fc2hub_url: string
  enable_jav321: boolean
  jav321_url: string
  enable_freejavbt: boolean
  freejavbt_url: string
  enable_aggregated_mode: boolean
  enable_poster_crop: boolean
  download_extra_fanart: boolean
  max_extra_fanart: number
  download_actor_photo: boolean
  fetch_trailer: boolean
  enable_translate: boolean
  translate_provider: string
  translate_endpoint: string
  translate_target_lang: string
  translate_api_key_set: boolean
  translate_secret_set: boolean
  python_service_url: string
  python_api_key_set: boolean
  auto_start_python: boolean
  min_request_interval: number
  max_request_interval: number
  write_sidecar_files: boolean
  proxy_url: string
  concurrency: number
  request_timeout: number
  max_retries: number
  field_priority?: Record<string, string[]>
  scheduler_enabled: boolean
  scheduler_hour: number
  scheduler_minute: number
  scheduler_library_ids?: string[]
  cookie_javbus_set: boolean
  cookie_javdb_set: boolean
  cookie_fanza_set: boolean
  cookie_mgstage_set: boolean
  cookie_fc2hub_set: boolean
  cookie_jav321_set: boolean
  cookie_freejavbt_set: boolean
  sources: JavSourceDescriptor[]
}

export interface JavSourceTestResult {
  source: string
  code: string
  url: string
  connectivity_ok: boolean
  identity_match_ok: boolean
  parse_ok: boolean
  image_access_ok: boolean
  actual_code?: string
  title?: string
  cover_url?: string
  parsed_fields?: string[]
  error_code?: string
  error_message?: string
  elapsed_ms: number
}

export interface JavCodeCandidate {
  canonical_code: string
  raw_segment: string
  code_type: string
  source: string
  confidence: string
}

export interface JavParseResult {
  status: 'recognized' | 'needs_review' | 'unrecognized'
  auto_bindable: boolean
  canonical_code: string
  raw_segment: string
  code_type: string
  part_index: number
  part_label: string
  version_tag: string
  has_chn_sub: boolean
  is_uncensored: boolean
  source: string
  reason: string
  candidates: JavCodeCandidate[]
}

export interface DryParseEntry {
  file_path: string
  file_name: string
  parse: JavParseResult
}

export interface JavFieldDiff {
  field: string
  before: string
  after: string
  source?: string
  locked: boolean
  will_apply: boolean
  reason?: string
}

export interface JavPreviewResponse {
  preview_id: string
  media_id: string
  library_id: string
  base_revision: number
  mode: string
  parse: JavParseResult
  candidate?: AdultMetadata & {
    actual_code?: string
    source_url?: string
    rating_scale?: number
    field_sources?: Record<string, string>
  }
  diffs: JavFieldDiff[]
  affected_files: number
  error_code?: string
  error_message?: string
  expires_at: string
}

export interface JavApplyResponse {
  media_id: string
  work_id: string
  change_id: string
  new_revision: number
  status: string
  idempotent?: boolean
  asset_queued?: number
}

export interface JavLibraryOverview {
  library_id: string
  total_files: number
  total_works: number
  pending: number
  succeeded: number
  partial: number
  needs_review: number
  failed: number
  ignored: number
  missing_cover: number
  failed_assets: number
}

export interface JavWorkFileView {
  media_id: string
  library_id: string
  work_id: string
  file_path: string
  title: string
  poster_path: string
  metadata_revision: number
  canonical_code: string
  code_type: string
  part_index: number
  part_label: string
  version_tag: string
  has_chn_sub: boolean
  manual_bound: boolean
  ignored: boolean
  parse_status: string
  candidate_codes_json: string
  parse_reason: string
  scrape_status: string
  error_code: string
  error_message: string
}

export interface JavScrapeJob {
  id: string
  library_id: string
  kind: string
  mode: string
  status: 'queued' | 'running' | 'paused' | 'completed' | 'cancelled' | 'failed'
  total: number
  queued: number
  running: number
  succeeded: number
  partial: number
  needs_review: number
  failed: number
  skipped: number
  cancelled: number
  dry_run: boolean
  only_unscraped: boolean
  aggregated: boolean
  concurrency: number
  error_message?: string
  created_at: string
  updated_at: string
}

export interface JavUserTagRef {
  id: string
  name: string
  category: string
}

export interface JavWorkActorRef {
  person_id: string
  name: string
  chinese_name?: string
  work_count?: number
}

export interface JavIdolSummary {
  person_id: string
  name: string
  chinese_name: string
  roman_name: string
  aliases: string[]
  height_cm: number
  cup: string
  bust: number
  waist: number
  hips: number
  birth_date: string
  work_count: number
  sample_work_id: string
  sample_code: string
  cover_work_id: string
  cover_crop_left: number
  has_avatar: boolean
  is_favorite: boolean
  favorite_order: number
}

export interface JavStudioSummary {
  name: string
  display_name: string
  aliases: string[]
  work_count: number
  sample_work_id: string
  sample_code: string
  prefixes: { prefix: string; work_count: number }[]
  series: string[]
  is_favorite: boolean
}

export interface JavSeriesSummary {
  name: string
  chinese_name: string
  studio_name: string
  work_count: number
  sample_work_id: string
  sample_code: string
  is_favorite: boolean
}

export interface JavPrefixSummary {
  prefix: string
  studios: string[]
  studio_name: string
  censor_mode: 'censored' | 'uncensored' | 'mixed'
  work_count: number
  sample_work_id: string
  sample_code: string
}

export interface JavTagFacetItem {
  id: string
  name: string
  category: string
  kind: 'custom' | 'scraped'
  count: number
}

export interface JavWorkListItem {
  id: string
  library_id: string
  code_type: string
  canonical_code: string
  title: string
  orig_title: string
  translated_title?: string
  maker: string
  studio: string
  label: string
  series_name: string
  series_chinese?: string
  release_date: string
  year: number
  duration: number
  rating: number
  cover_mode: 'poster' | 'cover'
  crop_offset_x?: number
  has_cover: boolean
  has_poster: boolean
  genres: string
  user_tags?: JavUserTagRef[]
  scrape_status: string
  needs_review: boolean
  is_uncensored?: boolean
  primary_media_id: string
  file_count: number
  version_count: number
  part_count: number
  sample_count?: number
  has_chn_sub: boolean
  quality_tag: string
  favorite_rating?: number
  favorite_group?: string
  actresses: string[]
  actor_details?: JavWorkActorRef[]
  watch_position: number
  watch_duration: number
  watch_completed: boolean
  created_at: string
  updated_at: string
}

export interface JavWorkFileDetail {
  media_id: string
  title: string
  file_path: string
  file_size: number
  duration: number
  width: number
  height: number
  video_codec: string
  part_index: number
  part_label: string
  version_tag: string
  is_primary: boolean
  has_chn_sub: boolean
  is_uncensored: boolean
  manual_bound: boolean
  ignored: boolean
  parse_status: string
  scrape_status: string
  error_code: string
  error_message: string
  metadata_revision: number
}

export interface JavWorkPersonDetail {
  person_id: string
  name: string
  orig_name: string
  role: string
  profile_url: string
  work_count: number
}

export interface JavChangeLog {
  id: string
  target_type: string
  target_id: string
  work_id: string
  base_revision: number
  new_revision: number
  source: string
  action: string
  reverted: boolean
  created_at: string
}

export interface JavWorkDetail {
  work: {
    id: string
    library_id: string
    code_type: string
    canonical_code: string
    title: string
    orig_title: string
    translated_title?: string
    overview: string
    original_plot: string
    maker: string
    studio: string
    label: string
    publisher: string
    series_name: string
    release_date: string
    year: number
    duration: number
    rating: number
    cover_mode: 'poster' | 'cover'
    crop_offset_x: number
    cover_path: string
    poster_path: string
    backdrop_path: string
    trailer_url: string
    website: string
    genres: string
    tags: string
    primary_source: string
    revision: number
    scrape_status: string
    is_uncensored?: boolean
  }
  field_sources: Record<string, string>
  extra_fanart: string[]
  user_tags?: JavUserTagRef[]
  series_chinese?: string
  favorite_rating?: number
  favorite_group?: string
  files: JavWorkFileDetail[]
  parts: JavWorkFileDetail[]
  versions: JavWorkFileDetail[]
  people: JavWorkPersonDetail[]
  recent_logs?: JavChangeLog[]
}

export interface JavFacetBucket {
  value: string
  count: number
}

export interface JavFacetsResponse {
  total_works: number
  missing_cover: number
  needs_review: number
  with_chn_sub: number
  actors: JavFacetBucket[]
  makers: JavFacetBucket[]
  series: JavFacetBucket[]
  years: JavFacetBucket[]
  tags: JavFacetBucket[]
}

export interface JavExportPreview {
  library_id: string
  total: number
  create_count: number
  skip_count: number
  overwrite_count: number
  conflict_count: number
  read_only_count: number
  items: Array<{
    media_id: string
    title: string
    code: string
    video_path: string
    target_files: string[]
    action: string
    reason?: string
  }>
}

export interface JavMigrationPreview {
  library_id: string
  total_media: number
  linkable: number
  needs_review: number
  skipped: number
  already_done: number
}

export const javAdminApi = {
  getConfig: () => api.get<{ data: JavConfigData }>('/admin/adult-scraper/config'),
  updateConfig: (payload: Record<string, unknown>) =>
    api.put<{ data: JavConfigData }>('/admin/adult-scraper/config', payload),
  listSources: () => api.get<{ data: JavSourceDescriptor[] }>('/admin/adult-scraper/sources'),
  testSource: (source: string, code = 'SSIS-001') =>
    api.post<{ data: JavSourceTestResult }>('/admin/adult-scraper/test-source', { source, code }),
  parseCode: (input: string, sibling_video_count = 1) =>
    api.post<{ data: JavParseResult }>('/admin/adult-scraper/parse', { input, sibling_video_count }),
  dryParseDirectory: (paths: string[], limit = 20) =>
    api.post<{ data: DryParseEntry[]; total: number; summary: Record<string, number> }>(
      '/admin/adult-scraper/dry-parse',
      { paths, limit },
    ),
  preview: (payload: {
    media_id: string
    code?: string
    parse_only?: boolean
    bypass_cache?: boolean
    mode?: 'fill-missing' | 'replace'
  }) => api.post<{ data: JavPreviewResponse }>('/admin/adult-scraper/preview', payload),
  apply: (payload: {
    media_id: string
    preview_id?: string
    expected_revision?: number
    mode?: 'fill-missing' | 'replace'
    fields?: string[]
    scope?: 'file' | 'group'
    idempotency_key?: string
    manual_bound?: boolean
  }) => api.post<{ data: JavApplyResponse }>('/admin/adult-scraper/apply', payload),
  undo: (change_id: string, force = false) =>
    api.post<{ data: JavApplyResponse }>('/admin/adult-scraper/undo', { change_id, force }),
  rebind: (payload: {
    media_id: string
    code?: string
    scope?: 'file' | 'group'
    ignored?: boolean
    unbind?: boolean
    split_part?: boolean
    part_index?: number
    version_tag?: string
    preview_only?: boolean
  }) =>
    api.post<{
      data: {
        affected_media_ids: string[]
        affected_count: number
        work_id?: string
        change_id?: string
        canonical_code?: string
        preview_only: boolean
      }
    }>('/admin/adult-scraper/rebind', payload),
  setPrimaryVersion: (workId: string, media_id: string) =>
    api.post(`/admin/adult-scraper/works/${workId}/primary`, { media_id }),
  updateCoverMode: (workId: string, payload: { cover_mode?: 'poster' | 'cover'; crop_offset_x?: number }) =>
    api.put(`/admin/adult-scraper/works/${workId}/cover`, payload),
  getOverview: (library_id?: string) =>
    api.get<{ data: JavLibraryOverview }>('/admin/adult-scraper/overview', { params: { library_id } }),
  listFiles: (params: {
    library_id?: string
    status?: string
    error_code?: string
    q?: string
    page?: number
    size?: number
  }) =>
    api.get<{ data: JavWorkFileView[]; total: number; page: number; size: number }>(
      '/admin/adult-scraper/files',
      { params },
    ),
  startBatch: (payload: {
    library_id: string
    media_ids?: string[]
    mode?: 'fill-missing' | 'replace' | 'only-assets'
    dry_run?: boolean
    only_unscraped?: boolean
    aggregated?: boolean
    concurrency?: number
  }) => api.post<{ data: JavScrapeJob; task_id: string }>('/admin/adult-scraper/batch/start', payload),
  listBatches: (library_id?: string, limit = 20) =>
    api.get<{ data: JavScrapeJob[] }>('/admin/adult-scraper/batch', { params: { library_id, limit } }),
  pauseBatch: (id: string) => api.post(`/admin/adult-scraper/batch/${id}/pause`),
  resumeBatch: (id: string) => api.post(`/admin/adult-scraper/batch/${id}/resume`),
  cancelBatch: (id: string) => api.post(`/admin/adult-scraper/batch/${id}/cancel`),
  retryFailed: (payload: { library_id?: string; job_id?: string; error_codes?: string[]; mode?: string }) =>
    api.post<{ data: JavScrapeJob; task_id: string }>('/admin/adult-scraper/retry-failed', payload),
  retryAssets: (payload: { library_id?: string; work_id?: string }) =>
    api.post<{ data: { succeeded: number; failed: number } }>('/admin/adult-scraper/retry-assets', payload),
  getReport: (library_id?: string, days = 30) =>
    api.get<{ data: Record<string, unknown> }>('/admin/adult-scraper/report', { params: { library_id, days } }),
  previewExport: (payload: {
    library_id: string
    media_ids?: string[]
    include_nfo?: boolean
    include_art?: boolean
    overwrite?: boolean
  }) => api.post<{ data: JavExportPreview }>('/admin/adult-scraper/export/preview', payload),
  executeExport: (payload: {
    library_id: string
    media_ids?: string[]
    include_nfo?: boolean
    include_art?: boolean
    overwrite?: boolean
  }) =>
    api.post<{ data: { exported: number; skipped: number; failed: number } }>(
      '/admin/adult-scraper/export',
      payload,
    ),
  previewMigration: (library_id: string) =>
    api.get<{ data: JavMigrationPreview }>('/admin/adult-scraper/migrate/preview', { params: { library_id } }),
  executeMigration: (library_id: string) =>
    api.post<{ data: JavMigrationPreview }>('/admin/adult-scraper/migrate/execute', { library_id }),
  getCacheStats: () =>
    api.get<{ data: { size: number; max_size: number; total_hit: number; ttl: string } }>(
      '/admin/adult-scraper/cache',
    ),
  clearCache: () => api.delete('/admin/adult-scraper/cache'),
  getScheduler: () =>
    api.get<{ data: { enabled: boolean; hour: number; minute: number; library_ids?: string[] } }>(
      '/admin/adult-scraper/scheduler',
    ),
  updateScheduler: (payload: { enabled?: boolean; hour?: number; minute?: number; library_ids?: string[] }) =>
    api.put('/admin/adult-scraper/scheduler', payload),
  runSchedulerNow: () => api.post('/admin/adult-scraper/scheduler/run'),
  createBrowserToken: (media_id: string) =>
    api.post<{ data: { token: string; media_id: string; library_id: string; expires_at: string } }>(
      '/admin/adult-scraper/browser/token',
      { media_id },
    ),
  getBrowserApiKey: () =>
    api.get<{ data: { configured: boolean; preview: string; created_at: string } }>(
      '/admin/adult-scraper/browser/api-key',
    ),
  rotateBrowserApiKey: () =>
    api.post<{ data: { token: string; preview: string; created_at: string } }>(
      '/admin/adult-scraper/browser/api-key',
    ),
  revokeBrowserApiKey: () =>
    api.delete<{ message: string }>('/admin/adult-scraper/browser/api-key'),
  updateWorkMeta: (
    workId: string,
    payload: {
      title?: string
      translated_title?: string
      maker?: string
      studio?: string
      series_name?: string
      release_date?: string
      duration?: number
      is_uncensored?: boolean
      genres?: string
      crop_offset_x?: number
      cover_mode?: 'poster' | 'cover'
    },
  ) => api.put(`/admin/adult-scraper/works/${workId}/meta`, payload),
  updateIdol: (
    personId: string,
    payload: {
      chinese_name?: string
      roman_name?: string
      aliases?: string[]
      height_cm?: number
      cup?: string
      bust?: number
      waist?: number
      hips?: number
      birth_date?: string
      cover_work_id?: string
      cover_crop_left?: number
    },
  ) => api.put(`/admin/adult-scraper/idols/${personId}`, payload),
  mergeIdols: (source_id: string, target_id: string) =>
    api.post('/admin/adult-scraper/idols/merge', { source_id, target_id }),
  enrichIdolAvatar: (personId: string) =>
    api.post<{ data: { person_id: string; avatar_path?: string; profile_updated?: boolean } }>(`/admin/adult-scraper/idols/${personId}/enrich`),
  enrichAllIdols: (library_id?: string) =>
    api.post<{ data: { total: number; enriched: number; skipped: number; failed: number } }>('/admin/adult-scraper/idols/enrich-all', { library_id }),
  mergeStudios: (source_name: string, target_name: string) =>
    api.post<{ data: { affected: number } }>('/admin/adult-scraper/studios/merge', { source_name, target_name }),
  updateSeriesTranslation: (name: string, chinese_name: string) =>
    api.put('/admin/adult-scraper/series/translation', { name, chinese_name }),
  getTranslateConfig: () =>
    api.get<{ data: JavTranslateConfigData }>('/admin/adult-scraper/translate/config'),
  updateTranslateConfig: (payload: Partial<{
    title_enabled: boolean
    title_auto: boolean
    series_enabled: boolean
    series_auto: boolean
    engine: JavTranslateEngineMode
  }>) => api.put<{ data: JavTranslateConfigData }>('/admin/adult-scraper/translate/config', payload),
  testTranslate: (payload?: { text?: string; engine?: JavTranslateEngineMode; kind?: 'title' | 'series' }) =>
    api.post<{ data: JavTranslateTestResult }>('/admin/adult-scraper/translate/test', payload || {}),
  translateWorksNow: (work_ids: string[], force = false) =>
    api.post<{ data: { translated: Record<string, string>; succeeded: number; failed: number; engine_used: string } }>(
      '/admin/adult-scraper/translate/works',
      { work_ids, force },
    ),
  translateSeriesNow: (names: string[], force = false) =>
    api.post<{ data: { translated: Record<string, string>; succeeded: number; failed: number; engine_used: string } }>(
      '/admin/adult-scraper/translate/series',
      { names, force },
    ),
  startBatchTranslateWorks: (mode: 'missing' | 'all' = 'missing', library_id?: string) =>
    api.post<{ data: JavTranslateJobState; message?: string }>('/admin/adult-scraper/translate/batch/works', { mode, library_id }),
  startBatchTranslateSeries: (mode: 'missing' | 'all' = 'missing') =>
    api.post<{ data: JavTranslateJobState; message?: string }>('/admin/adult-scraper/translate/batch/series', { mode }),
  cancelBatchTranslate: (kind: 'works' | 'series' | 'all' = 'all') =>
    api.post<{ data: { ok: boolean } }>('/admin/adult-scraper/translate/batch/cancel', { kind }),
}

export type JavTranslateEngineMode = 'auto' | 'free' | 'ai'

export interface JavTranslatePrefs {
  title_enabled: boolean
  title_auto: boolean
  series_enabled: boolean
  series_auto: boolean
  engine: JavTranslateEngineMode
}

export interface JavTranslateJobState {
  kind: 'works' | 'series'
  mode: 'missing' | 'all'
  running: boolean
  total: number
  done: number
  succeeded: number
  failed: number
  skipped: number
  engine_used: string
  last_error?: string
  started_at?: string
  finished_at?: string
}

export interface JavTranslateConfigData extends JavTranslatePrefs {
  ai_enabled: boolean
  ai_provider: string
  ai_model: string
  effective_engine: 'ai' | 'free' | 'ai_unavailable'
  free_providers: string[]
  stats: {
    works_total: number
    works_translated: number
    works_missing: number
    series_total: number
    series_translated: number
    series_missing: number
  }
  title_job?: JavTranslateJobState | null
  series_job?: JavTranslateJobState | null
}

export interface JavTranslateTestResult {
  source: string
  translated: string
  engine_used: string
  elapsed_ms: number
}

export const javCatalogApi = {
  listWorks: (params: {
    library_id?: string
    q?: string
    prefix?: string
    actor?: string
    actors?: string
    maker?: string
    studio?: string
    series?: string
    tag?: string
    tags?: string
    user_tags?: string
    year?: number | string
    censor?: 'censored' | 'uncensored' | ''
    solo_only?: boolean
    actor_count?: '1' | '2' | '3plus' | ''
    has_chn_sub?: boolean
    quality?: string
    unwatched?: boolean
    missing_cover?: boolean
    needs_review?: boolean
    favorite_only?: boolean
    min_fav_rating?: number
    sort?: string
    page?: number
    size?: number
  }) =>
    api.get<{ data: JavWorkListItem[]; total: number; page: number; size: number }>('/jav/works', { params }),
  getWorkDetail: (id: string) => api.get<{ data: JavWorkDetail }>(`/jav/works/${id}`),
  getWorkByMedia: (mediaId: string) => api.get<{ data: JavWorkDetail }>(`/jav/by-media/${mediaId}`),
  getFacets: (library_id?: string) => api.get<{ data: JavFacetsResponse }>('/jav/facets', { params: { library_id } }),
  listIdols: (params: {
    library_id?: string
    q?: string
    favorite_only?: boolean
    cup?: string
    min_height?: number
    max_height?: number
    sort?: string
    page?: number
    size?: number
  }) =>
    api.get<{ data: JavIdolSummary[]; total: number; cup_counts?: Record<string, number>; page: number; size: number }>('/jav/idols', { params }),
  listStudios: (params: { library_id?: string; q?: string; favorite_only?: boolean }) =>
    api.get<{ data: JavStudioSummary[]; total: number }>('/jav/studios', { params }),
  listSeries: (params: { library_id?: string; q?: string; favorite_only?: boolean }) =>
    api.get<{ data: JavSeriesSummary[]; total: number }>('/jav/series', { params }),
  getTranslatePrefs: () =>
    api.get<{ data: JavTranslatePrefs }>('/jav/translate/prefs'),
  listPrefixes: (library_id?: string) =>
    api.get<{ data: JavPrefixSummary[]; total: number }>('/jav/prefixes', { params: { library_id } }),
  listTags: (library_id?: string) =>
    api.get<{ data: JavTagFacetItem[]; total: number }>('/jav/tags', { params: { library_id } }),
  setWorkPreference: (workId: string, payload: { favorite_rating: number; favorite_group?: string }) =>
    api.put(`/jav/works/${workId}/preference`, payload),
  setEntityPreference: (payload: { entity_type: 'idol' | 'studio' | 'series'; entity_key: string; is_favorite: boolean }) =>
    api.put('/jav/entity-preference', payload),
  createUserTag: (payload: { name: string; category?: string }) =>
    api.post<{ data: JavUserTagRef }>('/jav/user-tags', payload),
  setWorkUserTags: (workId: string, tag_ids: string[]) =>
    api.put<{ data: JavUserTagRef[] }>(`/jav/works/${workId}/user-tags`, { tag_ids }),
  idolAvatarUrl: (personId: string, rev?: number, libraryId?: string) => {
    const token = useAuthStore.getState().token || ''
    const params = new URLSearchParams()
    if (token) params.set('token', token)
    if (typeof rev === 'number') params.set('v', String(rev))
    if (libraryId) params.set('library_id', libraryId)
    const qs = params.toString()
    const base = getResolvedApiBaseURL()
    return `${base}/jav/idols/${encodeURIComponent(personId)}/avatar${qs ? `?${qs}` : ''}`
  },
  workAssetUrl: (workId: string, kind: 'poster' | 'cover' | 'backdrop' | 'fanart' = 'poster', index?: number, rev?: number) => {
    const token = useAuthStore.getState().token || ''
    const params = new URLSearchParams()
    if (token) params.set('token', token)
    if (typeof index === 'number') params.set('index', String(index))
    if (typeof rev === 'number') params.set('v', String(rev))
    const qs = params.toString()
    const base = getResolvedApiBaseURL()
    return `${base}/jav/assets/${encodeURIComponent(workId)}/${kind}${qs ? `?${qs}` : ''}`
  },
}
