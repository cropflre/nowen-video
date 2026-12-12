import { defineConfig } from 'cf/config'
import { workerConfig } from './cloudflare/config.mjs'

export default defineConfig(({ mode }) => ({ worker: workerConfig(mode) }))
