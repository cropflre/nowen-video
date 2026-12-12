const shared = {
  compatibilityDate: '2026-12-11',
  workersDev: true,
  assets: {
    notFoundHandling: 'single-page-application',
    runWorkerFirst: ['/api', '/api/*'],
  },
  env: { ASSETS: { type: 'assets' } },
}

export function workerConfig(mode) {
  if (mode === 'demo') {
    return {
      ...shared,
      name: 'nowen-video-oscar-demo',
      entrypoint: './demo/worker.mjs',
      assets: { ...shared.assets, runWorkerFirst: [...shared.assets.runWorkerFirst, '/demo-media/*.mp4'] },
    }
  }
  return {
    ...shared,
    name: 'nowen-video-cloudflare',
    entrypoint: './cloudflare/worker.mjs',
    previewUrls: false,
    env: { ...shared.env, CATALOG: { type: 'd1' }, MEDIA: { type: 'r2' } },
  }
}
