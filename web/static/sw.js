const CACHE_NAME = 'gopod-shell-v2';

const APP_SHELL = [
	'/',
	'/offline.html',
	'/manifest.webmanifest',
	'/favicon.ico',
	'/logo-180.png',
	'/logo-192.png',
	'/logo-512.png',
	'/logo-maskable-512.png'
];

const CACHEABLE_DESTINATIONS = new Set(['style', 'script', 'image', 'font', 'manifest']);

self.addEventListener('install', (event) => {
	event.waitUntil(
		caches
			.open(CACHE_NAME)
			.then((cache) => cache.addAll(APP_SHELL))
			.then(() => self.skipWaiting())
	);
});

self.addEventListener('activate', (event) => {
	event.waitUntil(
		caches
			.keys()
			.then((keys) =>
				Promise.all(
					keys
						.filter((key) => key.startsWith('gopod-') && key !== CACHE_NAME)
						.map((key) => caches.delete(key))
				)
			)
			.then(() => self.clients.claim())
	);
});

function isCacheableAsset(url, request) {
	if (url.pathname.startsWith('/_app/')) return true;
	if (CACHEABLE_DESTINATIONS.has(request.destination)) return true;
	return /\.(?:css|js|png|jpe?g|svg|ico|webmanifest|woff2?)$/i.test(url.pathname);
}

self.addEventListener('fetch', (event) => {
	const request = event.request;
	if (request.method !== 'GET') return;

	const url = new URL(request.url);
	if (url.origin !== self.location.origin) return;

	// Authenticated API, MCP, and streaming endpoints are always network-only.
	if (url.pathname === '/api' || url.pathname.startsWith('/api/')) return;

	if (request.mode === 'navigate') {
		event.respondWith(
			fetch(request)
				.then((response) => {
					if (response.ok) {
						const copy = response.clone();
						caches.open(CACHE_NAME).then((cache) => cache.put('/', copy));
					}
					return response;
				})
				.catch(async () => {
					const cachedShell = await caches.match('/');
					if (cachedShell) return cachedShell;
					const offline = await caches.match('/offline.html');
					return offline || Response.error();
				})
		);
		return;
	}

	if (!isCacheableAsset(url, request)) return;

	event.respondWith(
		caches.match(request).then((cached) => {
			const network = fetch(request)
				.then((response) => {
					const ct = (response?.headers?.get('content-type') || '').toLowerCase();
					if (response && response.ok && response.type === 'basic' && !ct.includes('text/html')) {
						const copy = response.clone();
						caches.open(CACHE_NAME).then((cache) => cache.put(request, copy));
					}
					return response;
				})
				.catch(() => cached);
			return cached || network;
		})
	);
});
