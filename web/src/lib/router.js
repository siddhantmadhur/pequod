import { writable } from 'svelte/store';

function parseHash() {
  const raw = window.location.hash || '';
  const stripped = raw.startsWith('#') ? raw.slice(1) : raw;
  const [pathPart, queryPart] = stripped.split('?');
  const path = pathPart && pathPart.startsWith('/') ? pathPart : `/${pathPart || ''}`;
  const params = new URLSearchParams(queryPart || '');
  return { path, params, raw };
}

export const route = writable(parseHash());

window.addEventListener('hashchange', () => {
  route.set(parseHash());
});

export function navigate(path) {
  const target = path.startsWith('#') ? path : `#${path.startsWith('/') ? path : `/${path}`}`;
  if (window.location.hash === target) {
    route.set(parseHash());
    return;
  }
  window.location.hash = target;
}

export function matchRoute(path) {
  if (path === '/' || path === '') return { name: 'root', params: {} };
  if (path === '/wizard') return { name: 'wizard', params: {} };
  if (path === '/login') return { name: 'login', params: {} };
  if (path === '/register') return { name: 'register', params: {} };
  if (path === '/oauth-callback') return { name: 'oauth-callback', params: {} };
  if (path === '/pending-approval') return { name: 'pending-approval', params: {} };
  if (path === '/account') return { name: 'account', params: {} };
  if (path === '/admin') return { name: 'admin', params: {} };
  if (path === '/browse') return { name: 'browse', params: {} };

  const itemMatch = path.match(/^\/item\/([^/]+)$/);
  if (itemMatch) return { name: 'item', params: { id: decodeURIComponent(itemMatch[1]) } };

  const playMatch = path.match(/^\/play\/([^/]+)$/);
  if (playMatch) return { name: 'play', params: { id: decodeURIComponent(playMatch[1]) } };

  return { name: 'unknown', params: {} };
}
