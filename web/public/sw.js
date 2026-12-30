// Deliberately caches nothing: prices, gold and the app itself always come from
// the network, so no player can get stuck on old data or an old version. Its only
// job is to answer a page load that cannot reach the site. The page is part of
// this file so that not even that needs a cache.
//
// To retire it, replace this file with one that calls registration.unregister()
// on activate. Deleting the file leaves the installed copy running.

const OFFLINE_PAGE = `<!doctype html>
<html lang="zh-Hant">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="theme-color" content="#2c0f1c">
<title>沒有連線 - 競技場拍賣行</title>
<style>
  body { margin: 0; min-height: 100dvh; display: grid; place-items: center; background: #2c0f1c; color: #2c1712;
         font-family: "Noto Sans TC", "PingFang TC", "Microsoft JhengHei", system-ui, sans-serif; }
  main { box-sizing: border-box; width: calc(100% - 2rem); max-width: 24rem; padding: 2rem 1.5rem; text-align: center;
         background: #f7f0e2; border: 2px solid #a56f1d; }
  h1 { margin: 0 0 .75rem; font-size: 1.5rem; }
  p { margin: 0 0 1.5rem; line-height: 1.7; text-wrap: balance; }
  button { padding: .75rem 2rem; border: 0; font: inherit; font-weight: 700; color: #fff; background: #9b2219; cursor: pointer; }
</style>
</head>
<body>
<main>
  <h1>連不上競技場</h1>
  <p>請檢查網路連線。拍賣價格隨時在變，所以沒有連線時不會顯示。恢復連線後會自動重新載入。</p>
  <button type="button">重新載入</button>
</main>
<script>
  document.querySelector('button').addEventListener('click', () => location.reload())
  addEventListener('online', () => location.reload())
  // The network can be up while the site is not, and then no event tells.
  setInterval(async () => {
    if (document.hidden) return
    const res = await fetch('/', { cache: 'no-store' }).catch(() => null)
    if (res && res.ok) location.reload()
  }, 5000)
</script>
</body>
</html>`

self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()))

self.addEventListener('fetch', (event) => {
  // Everything else, the API and the event stream included, is left to the browser.
  if (event.request.mode !== 'navigate') return
  event.respondWith(
    fetch(event.request).catch(
      () => new Response(OFFLINE_PAGE, { status: 503, headers: { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'no-store' } }),
    ),
  )
})
