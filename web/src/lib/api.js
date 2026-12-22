const ACCESS_KEY = 'pequod_access_token';
const REFRESH_KEY = 'pequod_refresh_token';

export class ApiError extends Error {
  constructor(message, status = 0, details = null) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.details = details;
  }
}

export function getAccessToken() {
  return localStorage.getItem(ACCESS_KEY) || '';
}

export function getRefreshToken() {
  return localStorage.getItem(REFRESH_KEY) || '';
}

export function setTokens(accessToken, refreshToken) {
  if (accessToken) {
    localStorage.setItem(ACCESS_KEY, accessToken);
  }
  if (refreshToken) {
    localStorage.setItem(REFRESH_KEY, refreshToken);
  }
}

export function clearTokens() {
  localStorage.removeItem(ACCESS_KEY);
  localStorage.removeItem(REFRESH_KEY);
}

let onAuthExpired = null;
export function setAuthExpiredHandler(fn) {
  onAuthExpired = fn;
}

function extractTokenPair(payload) {
  if (!payload) return null;
  if (payload.access_token && payload.refresh_token) return payload;
  if (payload.data && payload.data.access_token && payload.data.refresh_token) return payload.data;
  if (payload.tokens && payload.tokens.access_token && payload.tokens.refresh_token) return payload.tokens;
  return null;
}

let refreshPromise = null;

async function refreshAccessToken() {
  if (refreshPromise) return refreshPromise;
  const rt = getRefreshToken();
  if (!rt) {
    clearTokens();
    return null;
  }

  refreshPromise = (async () => {
    try {
      const res = await fetch('/api/v1/auth/refresh', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${rt}`
        },
        body: JSON.stringify({ refresh_token: rt })
      });
      if (!res.ok) {
        clearTokens();
        if (onAuthExpired) onAuthExpired();
        return null;
      }
      const data = await res.json().catch(() => null);
      const pair = extractTokenPair(data);
      if (!pair) {
        clearTokens();
        if (onAuthExpired) onAuthExpired();
        return null;
      }
      setTokens(pair.access_token, pair.refresh_token);
      return pair.access_token;
    } catch {
      clearTokens();
      if (onAuthExpired) onAuthExpired();
      return null;
    } finally {
      refreshPromise = null;
    }
  })();

  return refreshPromise;
}

async function parseErrorResponse(res) {
  const text = await res.text().catch(() => '');
  let parsed = null;
  try {
    parsed = text ? JSON.parse(text) : null;
  } catch {
    parsed = null;
  }
  const msg =
    (parsed && (parsed.message || parsed.msg || parsed.error)) ||
    text ||
    `Request failed with status ${res.status}`;
  return new ApiError(msg, res.status, parsed);
}

const NO_REFRESH_PATHS = new Set([
  '/api/v1/auth/login',
  '/api/v1/auth/refresh',
  '/api/v1/auth/register',
  '/api/v1/wizard/setup'
]);

export async function request(path, options = {}) {
  const { method = 'GET', body = undefined, headers = {}, auth = true, retryOn401 = true } = options;

  const reqHeaders = { ...headers };
  let reqBody = body;
  if (body !== undefined && !(body instanceof FormData) && typeof body !== 'string') {
    reqHeaders['Content-Type'] = reqHeaders['Content-Type'] || 'application/json';
    reqBody = JSON.stringify(body);
  }

  if (auth) {
    const token = getAccessToken();
    if (token) {
      reqHeaders['Authorization'] = `Bearer ${token}`;
    }
  }

  const res = await fetch(path, {
    method,
    headers: reqHeaders,
    body: reqBody
  });

  if (res.status === 401 && auth && retryOn401 && !NO_REFRESH_PATHS.has(path) && getRefreshToken()) {
    const newAccess = await refreshAccessToken();
    if (newAccess) {
      return request(path, { ...options, retryOn401: false });
    }
  }

  if (!res.ok) {
    throw await parseErrorResponse(res);
  }

  if (res.status === 204) return null;
  const contentType = res.headers.get('content-type') || '';
  if (contentType.includes('application/json')) {
    return res.json();
  }
  const text = await res.text().catch(() => '');
  if (!text) return null;
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}

export function buildQuery(params = {}) {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === '') continue;
    sp.set(k, String(v));
  }
  const q = sp.toString();
  return q ? `?${q}` : '';
}

export function imageUrl(itemId, type = 'primary', opts = {}) {
  const query = buildQuery({
    maxWidth: opts.maxWidth,
    maxHeight: opts.maxHeight,
    quality: opts.quality
  });
  return `/api/v1/media/${itemId}/images/${type}${query}`;
}

export function subtitleUrl(mediaId, streamIndex, format = 'vtt') {
  const token = getAccessToken();
  const q = token ? `?token=${encodeURIComponent(token)}` : '';
  return `/api/v1/media/${mediaId}/subtitles/${streamIndex}.${format}${q}`;
}

export function withStreamToken(url) {
  if (!url) return '';
  const token = getAccessToken();
  if (!token) return url;
  if (url.includes('token=')) return url;
  const sep = url.includes('?') ? '&' : '?';
  return `${url}${sep}token=${encodeURIComponent(token)}`;
}

function asArray(res) {
  if (Array.isArray(res)) return res;
  if (res && Array.isArray(res.items)) return res.items;
  if (res && Array.isArray(res.data)) return res.data;
  return [];
}

function asPaged(res) {
  if (Array.isArray(res)) return { items: res, total: res.length };
  if (res && Array.isArray(res.items)) return { items: res.items, total: res.total ?? res.items.length };
  return { items: [], total: 0 };
}

export const api = {
  // Server & Wizard
  getServerInfo: () => request('/api/v1/server/info', { auth: false }),
  wizardSetup: async (payload) => {
    const res = await request('/api/v1/wizard/setup', { method: 'POST', body: payload, auth: false });
    const pair = extractTokenPair(res);
    if (pair) setTokens(pair.access_token, pair.refresh_token);
    return res;
  },
  wizardFinish: () => request('/api/v1/wizard/finish', { method: 'POST' }),
  listFolders: (directory = '') => request(`/api/v1/server/folders${buildQuery({ directory })}`),

  // Auth & OAuth
  login: async (username, password) => {
    const res = await request('/api/v1/auth/login', {
      method: 'POST',
      auth: false,
      body: {
        username,
        password,
        device: 'web-browser',
        device_name: navigator.userAgent.slice(0, 60) || 'Browser',
        client_name: 'Pequod Web',
        client_version: '0.2.0'
      }
    });
    const pair = extractTokenPair(res);
    if (pair) setTokens(pair.access_token, pair.refresh_token);
    return res;
  },
  logout: async () => {
    try {
      await request('/api/v1/auth/logout', { method: 'POST' });
    } finally {
      clearTokens();
    }
  },
  registerWithInvite: async (payload) => {
    const res = await request('/api/v1/auth/register', { method: 'POST', auth: false, body: payload });
    const pair = extractTokenPair(res);
    if (pair) setTokens(pair.access_token, pair.refresh_token);
    return res;
  },
  getInvite: (token) => request(`/api/v1/auth/invites/${encodeURIComponent(token)}`, { auth: false }),
  getOAuthProviders: () => request('/api/v1/auth/oauth/providers', { auth: false }).then(asArray),
  oauthStartUrl: (provider, inviteToken = '') =>
    `/api/v1/auth/oauth/${encodeURIComponent(provider)}/start${buildQuery({ invite_token: inviteToken })}`,

  // Current User
  getMe: () => request('/api/v1/users/me'),
  updateMe: (payload) => request('/api/v1/users/me', { method: 'PATCH', body: payload }),
  changePassword: (current_password, new_password) =>
    request('/api/v1/users/me/password', { method: 'POST', body: { current_password, new_password } }),
  getMyOAuth: () => request('/api/v1/users/me/oauth').then(asArray),
  startLinkOAuth: (provider) => request(`/api/v1/users/me/oauth/${encodeURIComponent(provider)}/start`),
  unlinkOAuth: (provider) => request(`/api/v1/users/me/oauth/${encodeURIComponent(provider)}`, { method: 'DELETE' }),

  listAppPasswords: () => request('/api/v1/users/me/jellyfin-passwords').then(asArray),
  createAppPassword: (name, password = '') =>
    request('/api/v1/users/me/jellyfin-passwords', { method: 'POST', body: { name, password } }),
  revokeAppPassword: (id) => request(`/api/v1/users/me/jellyfin-passwords/${id}`, { method: 'DELETE' }),

  listMySessions: () => request('/api/v1/users/me/sessions').then(asArray),
  revokeMySession: (id) => request(`/api/v1/users/me/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  getMyHistory: (offset = 0, limit = 50) =>
    request(`/api/v1/users/me/history${buildQuery({ offset, limit })}`).then(asPaged),

  // Admin
  adminListUsers: () => request('/api/v1/admin/users').then(asArray),
  adminCreateUser: (payload) => request('/api/v1/admin/users', { method: 'POST', body: payload }),
  adminUpdateUser: (id, payload) => request(`/api/v1/admin/users/${id}`, { method: 'PATCH', body: payload }),
  adminDeleteUser: (id) => request(`/api/v1/admin/users/${id}`, { method: 'DELETE' }),
  adminSetUserLibraries: (id, all_libraries, library_ids) =>
    request(`/api/v1/admin/users/${id}/libraries`, {
      method: 'PUT',
      body: { all_libraries, library_ids }
    }),
  adminApproveUser: (id) => request(`/api/v1/admin/users/${id}/approve`, { method: 'POST' }),

  adminListInvites: () => request('/api/v1/admin/invites').then(asArray),
  adminCreateInvite: (payload) => request('/api/v1/admin/invites', { method: 'POST', body: payload }),
  adminRevokeInvite: (id) => request(`/api/v1/admin/invites/${id}`, { method: 'DELETE' }),

  adminGetActivity: (offset = 0, limit = 50) =>
    request(`/api/v1/admin/activity${buildQuery({ offset, limit })}`).then(asPaged),
  adminGetStats: (days = 30) => request(`/api/v1/admin/stats${buildQuery({ days })}`),
  adminListStreamingSessions: () => request('/api/v1/admin/streaming/sessions').then(asArray),
  adminKillStreamingSession: (id) =>
    request(`/api/v1/admin/streaming/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Libraries
  listLibraries: () => request('/api/v1/libraries').then(asArray),
  createLibrary: (payload) => request('/api/v1/libraries', { method: 'POST', body: payload }),
  updateLibrary: (id, payload) => request(`/api/v1/libraries/${id}`, { method: 'PATCH', body: payload }),
  deleteLibrary: (id) => request(`/api/v1/libraries/${id}`, { method: 'DELETE' }),
  scanLibrary: (id) => request(`/api/v1/libraries/${id}/scan`, { method: 'POST' }),

  // Items
  queryItems: (params = {}) => request(`/api/v1/items${buildQuery(params)}`).then(asPaged),
  getItem: (id) => request(`/api/v1/items/${id}`),
  getItemChildren: (id) => request(`/api/v1/items/${id}/children`).then(asArray),
  getContinueWatching: (limit = 20) =>
    request(`/api/v1/items/continue-watching${buildQuery({ limit })}`).then(asArray),
  getNextUp: (limit = 20, seriesId = null) =>
    request(`/api/v1/items/next-up${buildQuery({ limit, series_id: seriesId })}`).then(asArray),
  getLatest: (limit = 20, libraryId = null) =>
    request(`/api/v1/items/latest${buildQuery({ limit, library_id: libraryId })}`).then(asArray),
  searchItems: (q, limit = 30) =>
    request(`/api/v1/search${buildQuery({ q, search: q, limit })}`).then(asPaged),

  updateProgress: (id, position_ticks) =>
    request(`/api/v1/items/${id}/progress`, { method: 'PUT', body: { position_ticks } }),
  setPlayed: (id, played) =>
    request(`/api/v1/items/${id}/played`, { method: played ? 'POST' : 'DELETE' }),
  setFavorite: (id, favorite) =>
    request(`/api/v1/items/${id}/favorite`, { method: favorite ? 'POST' : 'DELETE' }),

  // Collections & Playlists
  listCollections: () => request('/api/v1/collections').then(asArray),
  createCollection: (payload) => request('/api/v1/collections', { method: 'POST', body: payload }),
  getCollection: (id) => request(`/api/v1/collections/${id}`),
  deleteCollection: (id) => request(`/api/v1/collections/${id}`, { method: 'DELETE' }),
  addCollectionItems: (id, item_ids) =>
    request(`/api/v1/collections/${id}/items`, { method: 'POST', body: { item_ids } }),
  removeCollectionItems: (id, item_ids) =>
    request(`/api/v1/collections/${id}/items`, { method: 'DELETE', body: { item_ids } }),

  listPlaylists: () => request('/api/v1/playlists').then(asArray),
  createPlaylist: (payload) => request('/api/v1/playlists', { method: 'POST', body: payload }),
  getPlaylist: (id) => request(`/api/v1/playlists/${id}`),
  deletePlaylist: (id) => request(`/api/v1/playlists/${id}`, { method: 'DELETE' }),
  addPlaylistItems: (id, item_ids) =>
    request(`/api/v1/playlists/${id}/items`, { method: 'POST', body: { item_ids } }),
  removePlaylistItems: (id, item_ids) =>
    request(`/api/v1/playlists/${id}/items`, { method: 'DELETE', body: { item_ids } }),

  // Media Playback
  getPlaybackInfo: (id, payload = {}) =>
    request(`/api/v1/media/${id}/playback`, { method: 'POST', body: payload }),
  stopStreamingSession: (sessionId) =>
    request(`/api/v1/media/streams/${encodeURIComponent(sessionId)}`, { method: 'DELETE' })
};
