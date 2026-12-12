export default {
  async fetch(request, env) {
    const { pathname } = new URL(request.url)
    if (pathname === '/api' || pathname.startsWith('/api/')) {
      return Response.json({ error: '演示数据在浏览器内运行' }, { status: 404 })
    }

    const range = request.headers.get('Range')
    const upstream = new Request(request)
    upstream.headers.delete('Range')
    upstream.headers.delete('If-Range')
    const asset = await env.ASSETS.fetch(upstream)
    const headers = new Headers(asset.headers)
    if (!asset.ok || headers.get('Content-Type') !== 'video/mp4') return asset

    headers.set('Accept-Ranges', 'bytes')
    const ifRange = request.headers.get('If-Range')
    const matchesAsset = !ifRange || ifRange === headers.get('ETag') || ifRange === headers.get('Last-Modified')
    const bytes = range?.match(/^bytes=(\d*)-(\d*)$/i)
    if (request.method !== 'GET' || !matchesAsset || !bytes || (!bytes[1] && !bytes[2])) {
      return new Response(asset.body, { status: asset.status, headers })
    }

    const data = await asset.arrayBuffer()
    const size = data.byteLength
    const start = bytes[1] ? Number(bytes[1]) : Math.max(0, size - Number(bytes[2]))
    const end = bytes[1] && bytes[2] ? Math.min(size - 1, Number(bytes[2])) : size - 1
    if (start >= size || start > end) {
      headers.set('Content-Range', `bytes */${size}`)
      headers.set('Content-Length', '0')
      return new Response(null, { status: 416, headers })
    }

    headers.set('Content-Range', `bytes ${start}-${end}/${size}`)
    headers.set('Content-Length', String(end - start + 1))
    return new Response(data.slice(start, end + 1), { status: 206, headers })
  },
}
