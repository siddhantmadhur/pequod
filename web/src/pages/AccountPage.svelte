<script>
  import { onMount } from 'svelte';
  import { api } from '../lib/api.js';
  import { currentUser, loadCurrentUser, serverInfo } from '../lib/store.js';
  import { formatDate, formatDurationSeconds } from '../lib/format.js';

  let displayName = '';
  let email = '';
  let avatarUrl = '';
  let profileMsg = '';
  let profileErr = '';
  let savingProfile = false;

  let currentPassword = '';
  let newPassword = '';
  let confirmNewPassword = '';
  let pwMsg = '';
  let pwErr = '';
  let savingPw = false;

  let enabledProviders = [];
  let linkedOAuth = [];
  let oauthErr = '';
  let oauthMsg = '';

  let appPasswords = [];
  let newAppName = '';
  let newAppCustomPw = '';
  let createdSecret = null; // { app_password, password }
  let copied = false;
  let appPwErr = '';
  let creatingAppPw = false;

  let sessions = [];
  let sessErr = '';

  let history = [];
  let historyTotal = 0;
  let histErr = '';

  $: jellyfinUrl = `${window.location.origin}${$serverInfo?.jellyfin_base_path || '/jellyfin'}`;

  function syncProfileFields(u) {
    if (!u) return;
    displayName = u.display_name || '';
    email = u.email || '';
    avatarUrl = u.avatar_url || '';
  }

  async function loadAll() {
    const user = await loadCurrentUser();
    syncProfileFields(user);

    await Promise.all([
      api.getOAuthProviders().then((p) => (enabledProviders = p)).catch(() => {}),
      api.getMyOAuth().then((l) => (linkedOAuth = l)).catch((e) => (oauthErr = e.message)),
      api.listAppPasswords().then((a) => (appPasswords = a)).catch((e) => (appPwErr = e.message)),
      api.listMySessions().then((s) => (sessions = s)).catch((e) => (sessErr = e.message)),
      api
        .getMyHistory(0, 50)
        .then((h) => {
          history = h.items;
          historyTotal = h.total;
        })
        .catch((e) => (histErr = e.message))
    ]);
  }

  onMount(loadAll);

  async function handleSaveProfile(e) {
    e.preventDefault();
    profileMsg = '';
    profileErr = '';
    savingProfile = true;
    try {
      await api.updateMe({
        display_name: displayName.trim(),
        email: email.trim(),
        avatar_url: avatarUrl.trim()
      });
      await loadCurrentUser();
      profileMsg = 'Profile updated.';
    } catch (err) {
      profileErr = err.message || 'Failed to update profile.';
    } finally {
      savingProfile = false;
    }
  }

  async function handleChangePassword(e) {
    e.preventDefault();
    pwMsg = '';
    pwErr = '';
    if (newPassword !== confirmNewPassword) {
      pwErr = 'New passwords do not match.';
      return;
    }
    savingPw = true;
    try {
      await api.changePassword(currentPassword, newPassword);
      currentPassword = '';
      newPassword = '';
      confirmNewPassword = '';
      pwMsg = 'Password updated.';
    } catch (err) {
      pwErr = err.message || 'Failed to change password.';
    } finally {
      savingPw = false;
    }
  }

  async function linkOAuth(provider) {
    oauthErr = '';
    try {
      const res = await api.startLinkOAuth(provider);
      if (res?.url) {
        window.location.href = res.url;
      } else {
        oauthErr = 'No OAuth redirect URL returned.';
      }
    } catch (err) {
      oauthErr = err.message || 'Failed to start OAuth linking.';
    }
  }

  async function unlinkOAuth(provider) {
    oauthErr = '';
    oauthMsg = '';
    try {
      await api.unlinkOAuth(provider);
      linkedOAuth = await api.getMyOAuth();
      oauthMsg = `Unlinked ${provider}.`;
    } catch (err) {
      oauthErr = err.message || 'Failed to unlink provider.';
    }
  }

  async function handleCreateAppPassword(e) {
    e.preventDefault();
    appPwErr = '';
    createdSecret = null;
    copied = false;
    if (!newAppName.trim()) {
      appPwErr = 'Device / label name is required.';
      return;
    }
    creatingAppPw = true;
    try {
      const res = await api.createAppPassword(newAppName.trim(), newAppCustomPw);
      createdSecret = res;
      newAppName = '';
      newAppCustomPw = '';
      appPasswords = await api.listAppPasswords();
    } catch (err) {
      appPwErr = err.message || 'Failed to create Jellyfin app password.';
    } finally {
      creatingAppPw = false;
    }
  }

  async function copySecret() {
    if (!createdSecret?.password) return;
    try {
      await navigator.clipboard.writeText(createdSecret.password);
      copied = true;
    } catch {
      copied = false;
    }
  }

  async function revokeAppPassword(id) {
    appPwErr = '';
    try {
      await api.revokeAppPassword(id);
      appPasswords = await api.listAppPasswords();
      sessions = await api.listMySessions();
    } catch (err) {
      appPwErr = err.message || 'Failed to revoke app password.';
    }
  }

  async function revokeSession(id) {
    sessErr = '';
    try {
      await api.revokeMySession(id);
      sessions = await api.listMySessions();
    } catch (err) {
      sessErr = err.message || 'Failed to revoke session.';
    }
  }
</script>

<h1>My Account</h1>

{#if $currentUser}
  <p class="muted">
    Signed in as <strong>{$currentUser.username}</strong>
    (Role: {$currentUser.role === 0 ? 'Admin' : 'User'}, UUID: <code>{$currentUser.uuid}</code>)
  </p>
{/if}

<section class="panel">
  <h2>Profile</h2>
  {#if profileErr}<div class="notice error">{profileErr}</div>{/if}
  {#if profileMsg}<div class="notice ok">{profileMsg}</div>{/if}
  <form class="stack" on:submit={handleSaveProfile}>
    <label class="field">
      <span>Display Name</span>
      <input type="text" bind:value={displayName} />
    </label>
    <label class="field">
      <span>Email</span>
      <input type="email" bind:value={email} />
    </label>
    <label class="field">
      <span>Avatar URL</span>
      <input type="text" bind:value={avatarUrl} placeholder="https://..." />
    </label>
    <div>
      <button type="submit" class="primary" disabled={savingProfile}>
        {savingProfile ? 'Saving...' : 'Save Profile'}
      </button>
    </div>
  </form>
</section>

<section class="panel">
  <h2>Jellyfin App Passwords</h2>
  <p class="muted">
    Jellyfin clients (Swiftfin, Findroid, Jellyfin Web, Jellyfin Media Player) must use a dedicated Jellyfin App Password
    instead of your primary Pequod password. Revoking an app password immediately invalidates its Jellyfin sessions.
  </p>
  <p>
    Jellyfin Server URL: <code>{jellyfinUrl}</code>
  </p>

  {#if appPwErr}<div class="notice error">{appPwErr}</div>{/if}

  {#if createdSecret}
    <div class="secret-box">
      <strong>New Jellyfin App Password Created ({createdSecret.app_password?.name})</strong>
      <p class="muted" style="margin: 0.25rem 0;">
        Copy this password now — it will never be shown again.
      </p>
      <div class="row">
        <code style="padding: 0.35rem 0.5rem; border: 1px solid var(--border); user-select: all;">
          {createdSecret.password}
        </code>
        <button type="button" class="primary" on:click={copySecret}>
          {copied ? 'Copied!' : 'Copy Password'}
        </button>
        <button type="button" on:click={() => (createdSecret = null)}>Dismiss</button>
      </div>
    </div>
  {/if}

  <form class="row" on:submit={handleCreateAppPassword} style="margin: 0.75rem 0;">
    <input type="text" bind:value={newAppName} placeholder="Client / Device name (e.g. Swiftfin iPhone)" required style="min-width: 220px;" />
    <input type="text" bind:value={newAppCustomPw} placeholder="Custom password (blank = auto-generate)" style="min-width: 240px;" />
    <button type="submit" class="primary" disabled={creatingAppPw}>
      {creatingAppPw ? 'Creating...' : 'Create App Password'}
    </button>
  </form>

  {#if appPasswords.length === 0}
    <p class="muted">No Jellyfin app passwords created yet.</p>
  {:else}
    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Name</th>
            <th>Created</th>
            <th>Last Used</th>
            <th>Status</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          {#each appPasswords as ap}
            <tr>
              <td><strong>{ap.name}</strong></td>
              <td>{formatDate(ap.created_at)}</td>
              <td>{formatDate(ap.last_used_at)}</td>
              <td>
                {#if ap.revoked_at}
                  <span class="badge">Revoked ({formatDate(ap.revoked_at)})</span>
                {:else}
                  <span class="badge">Active</span>
                {/if}
              </td>
              <td>
                {#if !ap.revoked_at}
                  <button type="button" class="danger" on:click={() => revokeAppPassword(ap.id)}>Revoke</button>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>

<section class="panel">
  <h2>Change Password</h2>
  {#if pwErr}<div class="notice error">{pwErr}</div>{/if}
  {#if pwMsg}<div class="notice ok">{pwMsg}</div>{/if}
  <form class="stack" on:submit={handleChangePassword}>
    <label class="field">
      <span>Current Password (leave blank if OAuth-only account)</span>
      <input type="password" bind:value={currentPassword} autocomplete="current-password" />
    </label>
    <label class="field">
      <span>New Password</span>
      <input type="password" bind:value={newPassword} required autocomplete="new-password" />
    </label>
    <label class="field">
      <span>Confirm New Password</span>
      <input type="password" bind:value={confirmNewPassword} required autocomplete="new-password" />
    </label>
    <div>
      <button type="submit" disabled={savingPw}>
        {savingPw ? 'Updating...' : 'Update Password'}
      </button>
    </div>
  </form>
</section>

<section class="panel">
  <h2>Linked OAuth Accounts</h2>
  {#if oauthErr}<div class="notice error">{oauthErr}</div>{/if}
  {#if oauthMsg}<div class="notice ok">{oauthMsg}</div>{/if}

  {#if linkedOAuth.length === 0}
    <p class="muted">No OAuth providers linked.</p>
  {:else}
    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Provider</th>
            <th>Email / Display Name</th>
            <th>Linked At</th>
            <th>Action</th>
          </tr>
        </thead>
        <tbody>
          {#each linkedOAuth as idn}
            <tr>
              <td><strong>{idn.provider}</strong></td>
              <td>{idn.email || idn.display_name || idn.provider_user_id}</td>
              <td>{formatDate(idn.created_at)}</td>
              <td>
                <button type="button" class="danger" on:click={() => unlinkOAuth(idn.provider)}>Unlink</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}

  {#if enabledProviders.length > 0}
    <div class="row" style="margin-top: 0.75rem;">
      {#each enabledProviders as p}
        {#if !linkedOAuth.some((l) => l.provider === p.name)}
          <button type="button" on:click={() => linkOAuth(p.name)}>
            Link {p.display_name || p.name}
          </button>
        {/if}
      {/each}
    </div>
  {/if}
</section>

<section class="panel">
  <h2>Active Sessions</h2>
  {#if sessErr}<div class="notice error">{sessErr}</div>{/if}
  {#if sessions.length === 0}
    <p class="muted">No active sessions.</p>
  {:else}
    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Type</th>
            <th>Client / Device</th>
            <th>Remote Addr</th>
            <th>Last Activity</th>
            <th>Action</th>
          </tr>
        </thead>
        <tbody>
          {#each sessions as s}
            <tr>
              <td><span class="badge">{s.session_type}</span></td>
              <td>{s.client_name || '—'} / {s.device_name || s.device_id || '—'}</td>
              <td><code>{s.remote_addr || '—'}</code></td>
              <td>{formatDate(s.last_activity_at)}</td>
              <td>
                <button type="button" class="danger" on:click={() => revokeSession(s.id)}>Revoke</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>

<section class="panel">
  <h2>Watch History ({historyTotal})</h2>
  {#if histErr}<div class="notice error">{histErr}</div>{/if}
  {#if history.length === 0}
    <p class="muted">No playback history yet.</p>
  {:else}
    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Item</th>
            <th>Client / Device</th>
            <th>Method</th>
            <th>Duration</th>
            <th>Started</th>
          </tr>
        </thead>
        <tbody>
          {#each history as h}
            <tr>
              <td>
                <a href={`#/item/${h.item_id}`}>{h.item_title || `Item #${h.item_id}`}</a>
                {#if h.media_type}<span class="muted">({h.media_type})</span>{/if}
              </td>
              <td>{h.client_name || '—'} / {h.device_name || '—'}</td>
              <td><span class="badge">{h.play_method}</span></td>
              <td>{formatDurationSeconds(h.duration_seconds)}</td>
              <td>{formatDate(h.started_at)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>
