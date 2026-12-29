import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'
import { cpSync, readFileSync } from 'node:fs'
import { writeWorkerBuild } from './cloudflare/build-worker.mjs'

// 开发环境使用项目专属高位端口，避开常见前端开发端口和影音服务端口。
// scripts/run-dev.bat 会在冲突时自动选择后续空闲端口，并通过环境变量覆盖这里。
const apiProxyTarget = process.env.VITE_API_PROXY_TARGET || 'http://localhost:28888'
const devPort = Number(process.env.WEB_PORT) || 28889

// 历史语言包仍保存旧版本文案。构建和开发转换阶段直接删除所有退役 Pulse 文案，
// 避免已经下线的功能名称继续进入生产 JS，或被旧组件意外重新渲染。
function stripRetiredLocaleEntries(): Plugin {
  return {
    name: 'strip-retired-locale-entries',
    enforce: 'pre',
    transform(code, id) {
      const normalizedId = id.replace(/\\/g, '/')
      if (!normalizedId.includes('/src/i18n/locales/')) return null

      const stripped = code.replace(
        /^\s*'(?:nav\.pulse|pulse\.[^']+)':\s*[^\n]*\r?\n/gm,
        '',
      )
      if (stripped === code) return null
      return { code: stripped, map: null }
    },
  }
}

export default defineConfig(({ mode }) => {
  // cf delegates the production build to the existing Vite frontend.
  const cloudflare = process.env.WORKERS_CI === '1' || process.env.CLOUDFLARE_VITE_FORCE_BUILD_OUTPUT === 'true'
  const demo = mode === 'demo'
  const outDir = demo ? 'dist-demo' : cloudflare ? 'dist-cloudflare' : 'dist'
  const outputPath = path.resolve(__dirname, outDir)

  return {
    plugins: [
      stripRetiredLocaleEntries(),
      react(),
      (demo || cloudflare) && {
        name: 'nowen-cloudflare-assets',
        transformIndexHtml: (html) => demo
          ? html.replace('<title>Nowen Video</title>', '<title>Nowen Video · 公开演示</title>')
          : html.replace('<title>Nowen Video</title>', '<title>Nowen Video · 私人片库</title>'),
        async writeBundle() {
          if (demo) cpSync(path.resolve(__dirname, 'demo/public'), outputPath, { recursive: true })
          if (cloudflare) await writeWorkerBuild(outputPath, mode)
        },
      },
    ],
    define: {
      'import.meta.env.VITE_APP_VERSION': JSON.stringify(process.env.VITE_APP_VERSION || JSON.parse(readFileSync(path.resolve(__dirname, 'package.json'), 'utf8')).version),
      ...(cloudflare && !demo ? { 'import.meta.env.MODE': JSON.stringify('cloudflare') } : {}),
    },
    resolve: {
      alias: { '@': path.resolve(__dirname, './src') },
    },
    server: {
      port: devPort,
      proxy: {
        '/api': {
          target: apiProxyTarget,
          changeOrigin: true,
          ws: true, // 支持WebSocket代理
        },
      },
    },
    build: { outDir, sourcemap: false },
  }
})
