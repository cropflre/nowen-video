import { copyFile, cp, mkdir, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { workerConfig } from './config.mjs'

const webRoot = fileURLToPath(new URL('..', import.meta.url))

export async function writeWorkerBuild(assetsDirectory, mode) {
  const output = join(webRoot, '.cloudflare/output/v1')
  const worker = join(output, 'workers/default')
  const { entrypoint, ...config } = workerConfig(mode)
  const source = join(webRoot, mode === 'demo' ? 'demo' : 'cloudflare')
  const modules = mode === 'demo' ? ['worker.mjs'] : ['worker.mjs', 'catalog.mjs', 'session.mjs', 'media.mjs']
  await rm(output, { recursive: true, force: true })
  await mkdir(join(worker, 'bundle'), { recursive: true })

  await Promise.all([
    cp(assetsDirectory, join(worker, 'assets'), { recursive: true }),
    ...modules.map((file) => copyFile(join(source, file), join(worker, 'bundle', file))),
    writeFile(join(output, 'config.json'), JSON.stringify({
      buildContext: { mode, isPreview: process.env.CLOUDFLARE_PREVIEW_BUILD === 'true' },
    })),
    writeFile(join(worker, 'worker.config.json'), JSON.stringify({
      ...config,
      manifest: {
        type: 'complete',
        mainModule: entrypoint.split('/').at(-1),
        modules: Object.fromEntries(modules.map((file) => [file, { type: 'esm' }])),
      },
    })),
  ])
}
