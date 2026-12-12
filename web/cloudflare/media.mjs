import { dbQuery, movieById, movieFields, publicMovie, text } from './catalog.mjs'
import { json, problem } from './session.mjs'

const partBytes = 8 * 1024 * 1024
const maxVideoBytes = 16 * 1024 * 1024 * 1024
const maxPosterBytes = 4 * 1024 * 1024
const videoKey = (id) => 'videos/' + id
const validId = (id) => /^[0-9a-f-]{36}$/.test(id || '')

export async function startUpload(request, env) {
  const input = await request.json().catch(() => null)
  if (!input) return problem('无法读取影片信息。')
  const filename = text(input.filename, 255)
  const mime = /\.webm$/i.test(filename) ? 'video/webm' : /\.(mp4|m4v)$/i.test(filename) ? 'video/mp4' : ''
  const size = Number(input.size)
  const requestedDuration = Number(input.duration)
  const duration = Number.isFinite(requestedDuration) && requestedDuration > 0 ? Math.min(requestedDuration, 864000) : 0
  const fields = movieFields(input)
  if (!fields.title || !mime || !Number.isSafeInteger(size) || size < 1 || size > maxVideoBytes) {
    return problem('请输入片名，并选择不超过 16 GiB 的 MP4、M4V 或 WebM 视频。')
  }

  const id = crypto.randomUUID()
  const upload = await env.MEDIA.createMultipartUpload(videoKey(id), { httpMetadata: { contentType: mime } })
  try {
    await dbQuery(env.CATALOG, `INSERT INTO movies
      (id, title, overview, year, genres, filename, mime, bytes, duration, upload_id, status, created_at)
      VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'uploading', ?)`,
      id, fields.title, fields.overview, fields.year, fields.genres, filename, mime, size,
      duration, upload.uploadId, new Date().toISOString(),
    ).run()
  } catch (error) {
    await upload.abort().catch(() => {})
    throw error
  }
  return json({ data: { id, part_size: partBytes } }, 201)
}

export async function uploadPart(request, env, id, rawPart) {
  if (!validId(id)) return problem('上传任务不存在。', 404)
  const row = await dbQuery(env.CATALOG, "SELECT * FROM movies WHERE id = ? AND status = 'uploading'", id).first()
  if (!row) return problem('上传任务不存在。', 404)
  const part = Number(rawPart)
  const count = Math.ceil(row.bytes / partBytes)
  const expected = part === count ? row.bytes - (count - 1) * partBytes : partBytes
  if (!Number.isInteger(part) || part < 1 || part > count || Number(request.headers.get('Content-Length')) !== expected) {
    return problem('分片大小或编号错误。')
  }
  const data = await request.arrayBuffer()
  if (data.byteLength !== expected) return problem('分片长度与声明不符。')
  const upload = env.MEDIA.resumeMultipartUpload(videoKey(id), row.upload_id)
  return json({ data: await upload.uploadPart(part, data) })
}

export async function finishUpload(request, env, id) {
  if (!validId(id)) return problem('上传任务不存在。', 404)
  const row = await dbQuery(env.CATALOG, 'SELECT * FROM movies WHERE id = ?', id).first()
  if (!row || row.status === 'deleting') return problem('上传任务不存在。', 404)
  if (row.status === 'ready') return json({ data: publicMovie(row) })
  const { parts } = await request.json().catch(() => ({}))
  const count = Math.ceil(row.bytes / partBytes)
  if (!Array.isArray(parts) || parts.length !== count || !parts.every((part, index) =>
    part?.partNumber === index + 1 && typeof part.etag === 'string' && part.etag.length > 0 && part.etag.length <= 1024)) {
    return problem('缺少视频分片，请重新上传。')
  }

  const key = videoKey(id)
  let object = await env.MEDIA.head(key)
  if (!object) {
    try {
      const upload = env.MEDIA.resumeMultipartUpload(key, row.upload_id)
      object = await upload.complete(parts.map(({ partNumber, etag }) => ({ partNumber, etag })))
    } catch (error) {
      // A previous completion may have reached R2 before D1 was updated.
      object = await env.MEDIA.head(key)
      if (!object) return problem('R2 尚未确认完整文件，请重试完成上传。', 409)
    }
  }
  if (object.size !== row.bytes) {
    await env.MEDIA.delete(key)
    return problem('视频尺寸校验失败，请重新上传。', 409)
  }
  await dbQuery(env.CATALOG, "UPDATE movies SET status = 'ready', upload_id = '' WHERE id = ? AND status = 'uploading'", id).run()
  const saved = await movieById(env.CATALOG, id)
  if (!saved) {
    await env.MEDIA.delete(key)
    return problem('这次上传已取消。', 409)
  }
  return json({ data: publicMovie(saved) }, 201)
}

export async function deleteMovie(env, id, onlyPending) {
  if (!validId(id)) return problem('影片不存在。', 404)
  const row = await dbQuery(env.CATALOG, `UPDATE movies SET status = 'deleting' WHERE id = ?
    AND (status = ? OR status = 'deleting') RETURNING *`, id, onlyPending ? 'uploading' : 'ready').first()
  if (!row) {
    const current = await dbQuery(env.CATALOG, 'SELECT status FROM movies WHERE id = ?', id).first()
    return current ? problem('影片状态已更改，请刷新片库。', 409) : json({})
  }
  if (row.upload_id) {
    const upload = env.MEDIA.resumeMultipartUpload(videoKey(id), row.upload_id)
    await upload.abort().catch(() => {})
  }
  await env.MEDIA.delete(row.poster ? [videoKey(id), row.poster] : videoKey(id))
  await env.CATALOG.batch([
    dbQuery(env.CATALOG, 'DELETE FROM history WHERE id = ?', id),
    dbQuery(env.CATALOG, 'DELETE FROM favorites WHERE id = ?', id),
    dbQuery(env.CATALOG, 'DELETE FROM playlist_items WHERE media_id = ?', id),
    dbQuery(env.CATALOG, "DELETE FROM movies WHERE id = ? AND status = 'deleting'", id),
  ])
  return json({})
}

export async function editMovie(request, env, row) {
  const input = await request.json().catch(() => null)
  if (!input) return problem('无法读取影片信息。')
  const fields = movieFields(input)
  if (!fields.title) return problem('请输入片名。')
  const updated = await dbQuery(env.CATALOG,
    "UPDATE movies SET title = ?, overview = ?, year = ?, genres = ? WHERE id = ? AND status = 'ready' RETURNING *",
    fields.title, fields.overview, fields.year, fields.genres, row.id,
  ).first()
  return updated ? json({ data: publicMovie(updated) }) : problem('影片不存在。', 404)
}

function imageType(bytes) {
  if (bytes[0] === 0xff && bytes[1] === 0xd8 && bytes[2] === 0xff) return 'image/jpeg'
  if ([0x89, 0x50, 0x4e, 0x47, 0xd, 0xa, 0x1a, 0xa].every((value, index) => bytes[index] === value)) return 'image/png'
  if ([0x52, 0x49, 0x46, 0x46].every((value, index) => bytes[index] === value)
    && [0x57, 0x45, 0x42, 0x50].every((value, index) => bytes[index + 8] === value)) return 'image/webp'
  return ''
}

export async function savePoster(request, env, row) {
  const length = Number(request.headers.get('Content-Length'))
  if (!length || length > maxPosterBytes) return problem('封面需小于 4 MiB。', 413)
  const bytes = new Uint8Array(await request.arrayBuffer())
  const contentType = imageType(bytes)
  if (!contentType) return problem('请选择 JPEG、PNG 或 WebP 图片。', 415)
  const key = 'posters/' + row.id + '/' + crypto.randomUUID()
  await env.MEDIA.put(key, bytes, { httpMetadata: { contentType } })
  const changed = await dbQuery(env.CATALOG,
    "UPDATE movies SET poster = ? WHERE id = ? AND status = 'ready' AND poster = ? RETURNING *",
    key, row.id, row.poster,
  ).first().catch(async (error) => {
    await env.MEDIA.delete(key).catch(() => {})
    throw error
  })
  if (!changed) {
    await env.MEDIA.delete(key)
    return problem('影片已变化，请刷新后重试。', 409)
  }
  if (row.poster) await env.MEDIA.delete(row.poster).catch(() => {})
  return json({ data: publicMovie(changed) })
}

function requestedRange(value, size) {
  const match = value?.match(/^bytes=(\d*)-(\d*)$/i)
  if (!match || (!match[1] && !match[2])) return null
  const start = match[1] ? Number(match[1]) : Math.max(0, size - Number(match[2]))
  const end = match[1] && match[2] ? Math.min(size - 1, Number(match[2])) : size - 1
  return start >= size || start > end ? null : { offset: start, length: end - start + 1 }
}

export async function streamVideo(request, env, row) {
  const head = await env.MEDIA.head(videoKey(row.id))
  if (!head) return problem('视频文件不存在。', 404)
  const headers = new Headers({
    'Content-Type': row.mime, 'X-Content-Type-Options': 'nosniff',
    'Cache-Control': 'private, no-store', 'Accept-Ranges': 'bytes',
    'Content-Length': String(head.size), ETag: head.httpEtag,
  })
  if (request.method === 'HEAD') return new Response(null, { headers })
  const rawRange = request.headers.get('Range')
  const ifRange = request.headers.get('If-Range')
  if (rawRange && (!ifRange || ifRange === head.httpEtag)) {
    const range = requestedRange(rawRange, head.size)
    if (!range) {
      headers.set('Content-Range', `bytes */${head.size}`)
      headers.set('Content-Length', '0')
      return new Response(null, { status: 416, headers })
    }
    const object = await env.MEDIA.get(videoKey(row.id), { range })
    if (!object) return problem('视频文件不存在。', 404)
    headers.set('Content-Range', `bytes ${range.offset}-${range.offset + range.length - 1}/${head.size}`)
    headers.set('Content-Length', String(range.length))
    return new Response(object.body, { status: 206, headers })
  }
  const object = await env.MEDIA.get(videoKey(row.id))
  return object ? new Response(object.body, { headers }) : problem('视频文件不存在。', 404)
}

export async function streamPoster(request, env, row) {
  if (!row.poster) {
    const url = new URL('/assets/nowen-video.svg', request.url)
    const fallback = await env.ASSETS.fetch(new Request(url, { method: request.method }))
    return new Response(fallback.body, { status: fallback.status, headers: {
      'Content-Type': 'image/svg+xml', 'Cache-Control': 'private, no-store',
    } })
  }
  const photo = request.method === 'HEAD' ? await env.MEDIA.head(row.poster) : await env.MEDIA.get(row.poster)
  if (!photo) return problem('封面不存在。', 404)
  return new Response(photo.body ?? null, { headers: {
    'Content-Type': photo.httpMetadata?.contentType || 'application/octet-stream',
    'Cache-Control': 'private, no-store', 'X-Content-Type-Options': 'nosniff',
  } })
}
