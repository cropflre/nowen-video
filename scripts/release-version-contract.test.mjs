import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
const root = fileURLToPath(new URL('..', import.meta.url))
const read = name => readFileSync(new URL('../' + name, import.meta.url), 'utf8')
const json = name => JSON.parse(read(name))
const version = json('package.json').version
const code = value => Number(execFileSync('bash', ['scripts/android-version.sh', value], { cwd: root, encoding: 'utf8' }).trim())

test('checked-in product versions match across root, Web, Go, Tauri, Cargo and Android', () => {
  assert.match(version, /^\d+\.\d+\.\d+$/)
  for (const name of ['package-lock.json','web/package-lock.json']) {
    const lock = json(name)
    assert.equal(lock.version, version, name)
    assert.equal(lock.packages[''].version, version, name + ': root entry')
  }
  assert.equal(json('web/package.json').version, version)
  assert.equal(json('desktop/src-tauri/tauri.conf.json').version, version)
  assert.equal(read('desktop/src-tauri/Cargo.toml').match(/^version = "([^"]+)"/m)?.[1], version)
  assert.equal(read('desktop/src-tauri/Cargo.lock').match(/name = "nowen-video-desktop"\nversion = "([^"]+)"/)?.[1], version)
  assert.equal(read('internal/version/version.go').match(/var Version = "([^"]+)"/)?.[1], version)
  const android = read('android/app/build.gradle.kts')
  assert.equal(android.match(/resolvedVersionName = versionNameInput \?: "([^"]+)"/)?.[1], version)
  assert.equal(Number(android.match(/versionCodeInput == null\) ([\d_]+)/)?.[1].replaceAll('_','')), code(version))
  assert.equal(json('browser-extension/manifest.json').version, '0.6.0', 'extension has its independent release number')
})

test('Android version code monotonicity across prior stable, candidates and final', () => {
  const versions = ['1.3.9','1.4.0-alpha.1','1.4.0-beta.1','1.4.0-rc.1','1.4.0-rc.99','1.4.0','1.4.1-rc.1','1.4.1']
  const codes = versions.map(code)
  assert.ok(codes.every((v,i) => i === 0 || v > codes[i-1]))
})

test('manual candidate workflows cannot publish a product release or Docker image', () => {
  for (const name of ['release-server','release-desktop','release-android']) {
    const workflow = read('.github/workflows/' + name + '.yml')
    assert.match(workflow, /\n  release:\n[\s\S]*?if: github\.event_name == 'push' && startsWith\(github\.ref, 'refs\/tags\//, name)
  }
  const server = read('.github/workflows/release-server.yml')
  assert.match(server, /push_docker:[\s\S]*?default: false/)
  assert.match(server, /build-docker:[\s\S]*?if: github\.event_name == 'push' && startsWith\(github.ref, 'refs\/tags\/v'\)/)
  const candidate = server.split('  candidate-docker:')[1].split('\n  release:')[0]
  assert.match(candidate, /if: github\.event_name == 'workflow_dispatch'/)
  assert.match(candidate, /push: false/)
  assert.doesNotMatch(candidate, /packages: write|docker\/login-action|push: true/)
  assert.match(read('.github/workflows/release-publish.yml'), /RUN_EVENT.*workflow_run\.event[\s\S]*?elif \[ "\$RUN_EVENT" = "push" \]/)
})


test('desktop package names match checksums and packaged macOS floor is stamped before signing', () => {
  const desktop = read('.github/workflows/release-desktop.yml')
  assert.match(desktop, /Nowen\.Video_\$\(\$env:NOWEN_VERSION\)_x64-setup\.exe/)
  assert.match(desktop, /Rename-Item -LiteralPath/)
  assert.match(desktop, /macos-bundle-minimum\.py "\$APP_BUNDLE" --stamp[\s\S]*?codesign --force --deep/)
})
