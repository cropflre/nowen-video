import { lazy, Suspense } from 'react'
import type { LibraryAdvancedSettings } from '@/types'
import { useServerProfileStore } from '@/stores/serverProfile'
import { Select } from './design-system'

const JavLibraryPresetPanel = lazy(() => import('./jav/JavLibraryPresetPanel'))

interface Props {
  paths: string[]
  settings: LibraryAdvancedSettings
  onChange: (patch: Partial<LibraryAdvancedSettings>) => void
}

export default function LibraryMetadataMode({ paths, settings, onChange }: Props) {
  const capability = useServerProfileStore((state) => state.manifest?.capabilities.adult_scraper)
  const useCodes = settings.content_mode === 'jav'
  if (!capability?.available) return null

  return (
    <div className="space-y-3">
      <label className="flex flex-wrap items-center justify-between gap-2 text-sm font-medium">
        元数据来源
        <Select
          aria-label="元数据来源"
          value={useCodes ? 'jav' : 'standard'}
          onChange={(event) => onChange({ content_mode: event.target.value === 'jav' ? 'jav' : 'standard' })}
        >
          <option value="standard">影视资料（按片名匹配）</option>
          <option value="jav">番号资料（按番号匹配）</option>
        </Select>
      </label>
      {useCodes && (
        <Suspense fallback={<div role="status">正在加载刮削设置…</div>}>
          <JavLibraryPresetPanel
            paths={paths}
            adultOnlineScrape={settings.adult_online_scrape ?? true}
            autoScrapeMetadata={settings.auto_scrape_metadata}
            preferLocalNFO={settings.prefer_local_nfo}
            globalScraperEnabled={capability.enabled}
            onChange={onChange}
          />
        </Suspense>
      )}
    </div>
  )
}
