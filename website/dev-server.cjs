const http = require('http')
const fs = require('fs')
const path = require('path')

const PORT = 8213
const SITE_BASE = '/'
const DIST_DIR = path.join(__dirname, 'dist')

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.ico': 'image/x-icon',
  '.woff': 'font/woff',
  '.woff2': 'font/woff2',
  '.ttf': 'font/ttf',
  '.txt': 'text/plain; charset=utf-8',
  '.webmanifest': 'application/manifest+json',
}

function send(res, status, body, headers = {}) {
  res.writeHead(status, { 'Cache-Control': 'no-store', ...headers })
  res.end(body)
}

function serveFilm(req, res, filePath, size) {
  const headers = { 'Content-Type': 'video/mp4', 'Accept-Ranges': 'bytes', 'Cache-Control': 'no-store' }
  const range = /^bytes=(\d*)-(\d*)$/.exec(req.headers.range || '')
  let start = 0
  let end = size - 1
  if (range && (range[1] || range[2])) {
    start = range[1] ? Number(range[1]) : Math.max(0, size - Number(range[2]))
    if (range[1] && range[2]) end = Math.min(end, Number(range[2]))
    if (start > end) return send(res, 416, '', { 'Content-Range': `bytes */${size}` })
    headers['Content-Range'] = `bytes ${start}-${end}/${size}`
  }
  headers['Content-Length'] = end - start + 1
  res.writeHead(headers['Content-Range'] ? 206 : 200, headers)
  if (req.method === 'HEAD' || !size) return res.end()
  const stream = fs.createReadStream(filePath, { start, end })
  res.on('close', () => stream.destroy())
  stream.on('error', error => res.destroy(error)).pipe(res)
}

function readFileOr(res, filePath, status, onError) {
  fs.readFile(filePath, (err, contents) => {
    if (err) return onError()
    const ext = path.extname(filePath).toLowerCase()
    send(res, status, contents, { 'Content-Type': MIME[ext] || 'application/octet-stream' })
  })
}

function serveStatic(req, res) {
  const urlPath = decodeURIComponent(req.url.split('?')[0])

  if (!urlPath.startsWith(SITE_BASE)) {
    return send(res, 404, 'Not Found')
  }

  const relPath = urlPath.slice(SITE_BASE.length)
  const base = path.join(DIST_DIR, relPath)
  if (base !== DIST_DIR && !base.startsWith(DIST_DIR + path.sep)) {
    return send(res, 403, 'Forbidden')
  }
  const notFound = () => {
    const notFoundPath = path.join(DIST_DIR, '404.html')
    readFileOr(res, notFoundPath, 404, () =>
      send(res, 404, 'Not Found: 缺少 dist/404.html，请先 npm run build（postbuild 会生成它）')
    )
  }
  fs.stat(base, (err, stat) => {
    if (!err && stat.isDirectory()) {
      return readFileOr(res, path.join(base, 'index.html'), 200, notFound)
    }
    if (!err && stat.isFile()) {
      if (path.extname(base).toLowerCase() === '.mp4') return serveFilm(req, res, base, stat.size)
      return readFileOr(res, base, 200, notFound)
    }
    notFound()
  })
}

const server = http.createServer(serveStatic)

server.listen(PORT, '127.0.0.1', () => {
  console.log(`Website preview server: http://127.0.0.1:${PORT}${SITE_BASE}`)
  console.log(`Serving ${DIST_DIR} (静态站，不代理任何后端)`)
})
