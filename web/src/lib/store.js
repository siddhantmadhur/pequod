import { writable } from 'svelte/store';
import { api, clearTokens, getAccessToken, setAuthExpiredHandler } from './api.js';
import { navigate } from './router.js';

export const serverInfo = writable(null);
export const currentUser = writable(null);
export const userOAuthIdentities = writable([]);
export const userLibraryIDs = writable([]);
export const authBootstrapped = writable(false);

function normalizeMeResponse(me) {
  if (!me) return { user: null, oauth: [], libs: [] };
  if (me.user) {
    return {
      user: me.user,
      oauth: me.oauth_identities || me.user.oauth_identities || [],
      libs: me.library_ids || me.user.library_ids || []
    };
  }
  const { oauth_identities, library_ids, ...user } = me;
  return {
    user,
    oauth: oauth_identities || [],
    libs: library_ids || []
  };
}

export async function loadServerInfo() {
  const info = await api.getServerInfo();
  serverInfo.set(info);
  return info;
}

export async function loadCurrentUser() {
  if (!getAccessToken()) {
    currentUser.set(null);
    userOAuthIdentities.set([]);
    userLibraryIDs.set([]);
    return null;
  }
  try {
    const me = await api.getMe();
    const { user, oauth, libs } = normalizeMeResponse(me);
    currentUser.set(user);
    userOAuthIdentities.set(oauth);
    userLibraryIDs.set(libs);
    return user;
  } catch (err) {
    if (err.status === 401 || err.status === 403) {
      clearTokens();
      currentUser.set(null);
      userOAuthIdentities.set([]);
      userLibraryIDs.set([]);
    }
    return null;
  }
}

export async function bootstrapApp() {
  setAuthExpiredHandler(() => {
    currentUser.set(null);
    userOAuthIdentities.set([]);
    userLibraryIDs.set([]);
    navigate('/login');
  });

  try {
    await loadServerInfo();
  } catch (err) {
    console.error('Failed to load server info:', err);
  }
  await loadCurrentUser();
  authBootstrapped.set(true);
}

export async function signOut() {
  await api.logout();
  currentUser.set(null);
  userOAuthIdentities.set([]);
  userLibraryIDs.set([]);
  navigate('/login');
}
