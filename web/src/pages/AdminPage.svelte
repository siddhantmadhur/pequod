<script>
  import { onMount } from 'svelte';
  import { api } from '../lib/api.js';
  import { currentUser } from '../lib/store.js';
  import { defaultPermissions, formatBitrate, formatDate, formatDurationSeconds } from '../lib/format.js';
  import FolderPicker from '../components/FolderPicker.svelte';

  let activeTab = 'libraries';
  let errMsg = '';
  let okMsg = '';

  // Libraries
  let libraries = [];
  let newLibName = '';
  let newLibType = 'movies';
  let newLibPath = '';
  let newLibDesc = '';
  let editingLibId = null;
  let editLibName = '';
  let editLibDesc = '';
  let editLibScan = true;

  // Users
  let users = [];
  let newUser = {
    username: '',
    password: '',
    email: '',
    display_name: '',
    role: 1,
    permissions: defaultPermissions(),
    library_ids: []
  };
  let editingUserId = null;
  let editUserRole = 1;
  let editPerms = defaultPermissions();
  let editLibIDs = [];

  // Invites
  let invites = [];
  let inviteEmail = '';
  let inviteRole = 1;
  let inviteMaxUses = 1;
  let inviteExpiresHours = 72;
  let inviteAllLibs = true;
  let inviteLibIDs = [];

  // Activity & Stats
  let stats = null;
  let activity = [];
  let activityTotal = 0;
  let activityOffset = 0;
  const activityLimit = 30;

  // Streaming sessions
  let streamingSessions = [];

  function formatUserLibraries(u) {
    if (u.permissions?.all_libraries) return 'All';
    if (!Array.isArray(u.library_ids) || u.library_ids.length === 0) return 'None';
    return u.library_ids
      .map((id) => libraries.find((l) => l.id === id)?.name || `#${id}`)
      .join(', ');
  }

  function flashOk(msg) {
    okMsg = msg;
    errMsg = '';
  }

  function flashErr(err) {
    errMsg = typeof err === 'string' ? err : err?.message || 'Operation failed';
    okMsg = '';
  }

  async function loadLibraries() {
    libraries = await api.listLibraries();
  }

  async function loadUsers() {
    users = await api.adminListUsers();
  }

  async function loadInvites() {
    invites = await api.adminListInvites();
  }

  async function loadActivityAndStats() {
    const [st, act] = await Promise.all([
      api.adminGetStats(30),
      api.adminGetActivity(activityOffset, activityLimit)
    ]);
    stats = st;
    activity = act.items;
    activityTotal = act.total;
  }

  async function loadStreamingSessions() {
    streamingSessions = await api.adminListStreamingSessions();
  }

  async function loadAll() {
    errMsg = '';
    try {
      await Promise.all([
        loadLibraries(),
        loadUsers(),
        loadInvites(),
        loadActivityAndStats(),
        loadStreamingSessions()
      ]);
    } catch (err) {
      flashErr(err);
    }
  }

  onMount(loadAll);

  // Library Actions
  async function handleAddLibrary(e) {
    e.preventDefault();
    try {
      await api.createLibrary({
        name: newLibName.trim(),
        path: newLibPath.trim(),
        media_type: newLibType,
        description: newLibDesc.trim()
      });
      newLibName = '';
      newLibPath = '';
      newLibDesc = '';
      await loadLibraries();
      flashOk('Library created.');
    } catch (err) {
      flashErr(err);
    }
  }

  function startEditLibrary(lib) {
    editingLibId = lib.id;
    editLibName = lib.name;
    editLibDesc = lib.description || '';
    editLibScan = lib.scan_enabled !== false;
  }

  async function saveLibraryEdit(id) {
    try {
      await api.updateLibrary(id, {
        name: editLibName.trim(),
        description: editLibDesc.trim(),
        scan_enabled: editLibScan
      });
      editingLibId = null;
      await loadLibraries();
      flashOk('Library updated.');
    } catch (err) {
      flashErr(err);
    }
  }

  async function deleteLibrary(id, name) {
    if (!confirm(`Delete library "${name}"? Media items in this library will be removed from the database.`)) return;
    try {
      await api.deleteLibrary(id);
      await loadLibraries();
      flashOk('Library deleted.');
    } catch (err) {
      flashErr(err);
    }
  }

  async function scanLibrary(id) {
    try {
      await api.scanLibrary(id);
      flashOk(`Scan triggered for library #${id}.`);
      setTimeout(() => loadLibraries().catch(() => {}), 1500);
    } catch (err) {
      flashErr(err);
    }
  }

  // User Actions
  async function handleCreateUser(e) {
    e.preventDefault();
    try {
      await api.adminCreateUser({
        username: newUser.username.trim(),
        password: newUser.password,
        email: newUser.email.trim() || undefined,
        display_name: newUser.display_name.trim() || undefined,
        role: Number(newUser.role),
        permissions: {
          ...newUser.permissions,
          max_bitrate: Number(newUser.permissions.max_bitrate) || 0
        },
        library_ids: newUser.permissions.all_libraries ? [] : newUser.library_ids
      });
      newUser = {
        username: '',
        password: '',
        email: '',
        display_name: '',
        role: 1,
        permissions: defaultPermissions(),
        library_ids: []
      };
      await loadUsers();
      flashOk('User created.');
    } catch (err) {
      flashErr(err);
    }
  }

  function startEditUser(u) {
    if (editingUserId === u.id) {
      editingUserId = null;
      return;
    }
    editingUserId = u.id;
    editUserRole = u.role;
    editPerms = {
      ...defaultPermissions(),
      ...(u.permissions || {})
    };
    editLibIDs = Array.isArray(u.library_ids) ? [...u.library_ids] : [];
  }

  function toggleID(list, id) {
    return list.includes(id) ? list.filter((x) => x !== id) : [...list, id];
  }

  async function saveUserPermissions(u) {
    try {
      await api.adminUpdateUser(u.id, {
        role: Number(editUserRole),
        permissions: {
          ...editPerms,
          max_bitrate: Number(editPerms.max_bitrate) || 0
        }
      });
      await api.adminSetUserLibraries(u.id, !!editPerms.all_libraries, editPerms.all_libraries ? [] : editLibIDs);
      editingUserId = null;
      await loadUsers();
      flashOk(`Updated permissions and library access for ${u.username}.`);
    } catch (err) {
      flashErr(err);
    }
  }

  async function approveUser(u) {
    try {
      await api.adminApproveUser(u.id);
      await loadUsers();
      flashOk(`Approved ${u.username}.`);
    } catch (err) {
      flashErr(err);
    }
  }

  async function toggleDisableUser(u) {
    try {
      await api.adminUpdateUser(u.id, { is_disabled: !u.is_disabled });
      await loadUsers();
      flashOk(`${u.is_disabled ? 'Enabled' : 'Disabled'} ${u.username}.`);
    } catch (err) {
      flashErr(err);
    }
  }

  async function deleteUser(u) {
    if (!confirm(`Delete user "${u.username}"?`)) return;
    try {
      await api.adminDeleteUser(u.id);
      await loadUsers();
      flashOk(`Deleted ${u.username}.`);
    } catch (err) {
      flashErr(err);
    }
  }

  // Invite Actions
  async function handleCreateInvite(e) {
    e.preventDefault();
    try {
      const perms = defaultPermissions();
      perms.all_libraries = inviteAllLibs;
      await api.adminCreateInvite({
        email: inviteEmail.trim() || undefined,
        role: Number(inviteRole),
        max_uses: Number(inviteMaxUses) || 1,
        expires_in_hours: Number(inviteExpiresHours) || 0,
        permissions: perms,
        library_ids: inviteAllLibs ? [] : inviteLibIDs
      });
      inviteEmail = '';
      inviteLibIDs = [];
      await loadInvites();
      flashOk('Invite created.');
    } catch (err) {
      flashErr(err);
    }
  }

  async function revokeInvite(id) {
    try {
      await api.adminRevokeInvite(id);
      await loadInvites();
      flashOk('Invite revoked.');
    } catch (err) {
      flashErr(err);
    }
  }

  function inviteSignupUrl(token) {
    return `${window.location.origin}/#/register?token=${encodeURIComponent(token)}`;
  }

  async function copyInviteUrl(token) {
    try {
      await navigator.clipboard.writeText(inviteSignupUrl(token));
      flashOk('Invite link copied to clipboard.');
    } catch {
      flashOk(`Invite URL: ${inviteSignupUrl(token)}`);
    }
  }

  // Streaming Sessions
  async function killStream(sessionId) {
    try {
      await api.adminKillStreamingSession(sessionId);
      await loadStreamingSessions();
      flashOk(`Terminated streaming session ${sessionId}.`);
    } catch (err) {
      flashErr(err);
    }
  }

  async function changeActivityPage(delta) {
    activityOffset = Math.max(0, activityOffset + delta);
    await loadActivityAndStats().catch(flashErr);
  }
</script>

<h1>Admin Dashboard</h1>

{#if errMsg}<div class="notice error">{errMsg}</div>{/if}
{#if okMsg}<div class="notice ok">{okMsg}</div>{/if}

<div class="tabs">
  <button type="button" class:active={activeTab === 'libraries'} on:click={() => (activeTab = 'libraries')}>
    Libraries ({libraries.length})
  </button>
  <button type="button" class:active={activeTab === 'users'} on:click={() => (activeTab = 'users')}>
    Users ({users.length})
  </button>
  <button type="button" class:active={activeTab === 'invites'} on:click={() => (activeTab = 'invites')}>
    Invites ({invites.length})
  </button>
  <button type="button" class:active={activeTab === 'activity'} on:click={() => { activeTab = 'activity'; loadActivityAndStats(); }}>
    Activity &amp; Stats
  </button>
  <button type="button" class:active={activeTab === 'streams'} on:click={() => { activeTab = 'streams'; loadStreamingSessions(); }}>
    Active Streams ({streamingSessions.length})
  </button>
</div>

{#if activeTab === 'libraries'}
  <section class="panel">
    <h2>Libraries</h2>
    {#if libraries.length === 0}
      <p class="muted">No libraries configured yet.</p>
    {:else}
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>Name</th>
              <th>Type</th>
              <th>Path</th>
              <th>Last Scanned</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            {#each libraries as lib}
              <tr>
                <td>{lib.id}</td>
                <td>
                  {#if editingLibId === lib.id}
                    <input type="text" bind:value={editLibName} />
                    <input type="text" bind:value={editLibDesc} placeholder="Description" style="margin-top: 0.25rem;" />
                    <label class="inline" style="margin-top: 0.25rem;">
                      <input type="checkbox" bind:checked={editLibScan} /> Scan enabled
                    </label>
                  {:else}
                    <strong>{lib.name}</strong>
                    {#if lib.description}<div class="muted">{lib.description}</div>{/if}
                  {/if}
                </td>
                <td><span class="badge">{lib.media_type}</span></td>
                <td><code>{lib.path}</code></td>
                <td>{formatDate(lib.last_scanned_at)}</td>
                <td class="row">
                  {#if editingLibId === lib.id}
                    <button type="button" class="primary" on:click={() => saveLibraryEdit(lib.id)}>Save</button>
                    <button type="button" on:click={() => (editingLibId = null)}>Cancel</button>
                  {:else}
                    <button type="button" class="primary" on:click={() => scanLibrary(lib.id)}>Scan</button>
                    <button type="button" on:click={() => startEditLibrary(lib)}>Edit</button>
                    <button type="button" class="danger" on:click={() => deleteLibrary(lib.id, lib.name)}>Delete</button>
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
    <h3>Add New Library</h3>
    <form class="stack" on:submit={handleAddLibrary}>
      <label class="field">
        <span>Library Name</span>
        <input type="text" bind:value={newLibName} required placeholder="Movies" />
      </label>
      <label class="field">
        <span>Media Type</span>
        <select bind:value={newLibType}>
          <option value="movies">Movies</option>
          <option value="series">TV Series</option>
        </select>
      </label>
      <FolderPicker bind:value={newLibPath} label="Library Folder Path" />
      <label class="field">
        <span>Description</span>
        <input type="text" bind:value={newLibDesc} />
      </label>
      <div>
        <button type="submit" class="primary">Add Library</button>
      </div>
    </form>
  </section>
{:else if activeTab === 'users'}
  <section class="panel">
    <h2>Users</h2>
    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th>User</th>
            <th>Role</th>
            <th>Status</th>
            <th>Permissions</th>
            <th>Last Login</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          {#each users as u}
            <tr>
              <td>
                <strong>{u.username}</strong>
                {#if u.display_name}<div class="muted">{u.display_name}</div>{/if}
                {#if u.email}<div class="muted">{u.email}</div>{/if}
              </td>
              <td>{u.role === 0 ? 'Admin' : 'User'}</td>
              <td>
                {#if !u.is_approved}
                  <span class="badge">Pending Approval</span>
                {:else if u.is_disabled}
                  <span class="badge">Disabled</span>
                {:else}
                  <span class="badge">Active</span>
                {/if}
              </td>
              <td class="muted">
                Direct: {u.permissions?.allow_direct_play ? 'Yes' : 'No'} |
                Transcode: {u.permissions?.allow_transcoding ? 'Yes' : 'No'} |
                Download: {u.permissions?.allow_download ? 'Yes' : 'No'} |
                Max: {formatBitrate(u.permissions?.max_bitrate)} |
                Libs: {formatUserLibraries(u)}
              </td>
              <td>{formatDate(u.last_login_at)}</td>
              <td class="row">
                {#if !u.is_approved}
                  <button type="button" class="primary" on:click={() => approveUser(u)}>Approve</button>
                {/if}
                <button type="button" on:click={() => startEditUser(u)}>
                  {editingUserId === u.id ? 'Close' : 'Permissions / ACL'}
                </button>
                {#if u.id !== $currentUser?.id}
                  <button type="button" on:click={() => toggleDisableUser(u)}>
                    {u.is_disabled ? 'Enable' : 'Disable'}
                  </button>
                  <button type="button" class="danger" on:click={() => deleteUser(u)}>Delete</button>
                {/if}
              </td>
            </tr>
            {#if editingUserId === u.id}
              <tr>
                <td colspan="6" style="background: var(--bg); padding: 0.85rem;">
                  <div class="stack" style="max-width: 720px;">
                    <strong>Edit Policy &amp; Library ACL for {u.username}</strong>
                    <div class="row">
                      <label class="field">
                        <span>Role</span>
                        <select bind:value={editUserRole}>
                          <option value={1}>User</option>
                          <option value={0}>Admin</option>
                        </select>
                      </label>
                      <label class="field">
                        <span>Max Bitrate (bps, 0 = unlimited)</span>
                        <input type="number" min="0" step="500000" bind:value={editPerms.max_bitrate} />
                      </label>
                    </div>
                    <div class="row">
                      <label class="inline">
                        <input type="checkbox" bind:checked={editPerms.allow_direct_play} /> Allow Direct Play
                      </label>
                      <label class="inline">
                        <input type="checkbox" bind:checked={editPerms.allow_transcoding} /> Allow Transcoding
                      </label>
                      <label class="inline">
                        <input type="checkbox" bind:checked={editPerms.allow_download} /> Allow Download
                      </label>
                      <label class="inline">
                        <input type="checkbox" bind:checked={editPerms.all_libraries} /> All Libraries
                      </label>
                    </div>

                    {#if !editPerms.all_libraries}
                      <div>
                        <span class="muted">Allowed Libraries:</span>
                        <div class="row" style="margin-top: 0.35rem;">
                          {#each libraries as lib}
                            <label class="inline">
                              <input
                                type="checkbox"
                                checked={editLibIDs.includes(lib.id)}
                                on:change={() => (editLibIDs = toggleID(editLibIDs, lib.id))}
                              />
                              {lib.name}
                            </label>
                          {/each}
                        </div>
                      </div>
                    {/if}

                    <div class="row">
                      <button type="button" class="primary" on:click={() => saveUserPermissions(u)}>
                        Save User Policy
                      </button>
                      <button type="button" on:click={() => (editingUserId = null)}>Cancel</button>
                    </div>
                  </div>
                </td>
              </tr>
            {/if}
          {/each}
        </tbody>
      </table>
    </div>
  </section>

  <details>
    <summary>Create User Manually</summary>
    <form class="stack" style="margin-top: 0.75rem;" on:submit={handleCreateUser}>
      <label class="field">
        <span>Username</span>
        <input type="text" bind:value={newUser.username} required />
      </label>
      <label class="field">
        <span>Password</span>
        <input type="password" bind:value={newUser.password} required />
      </label>
      <label class="field">
        <span>Email (optional)</span>
        <input type="email" bind:value={newUser.email} />
      </label>
      <label class="field">
        <span>Display Name (optional)</span>
        <input type="text" bind:value={newUser.display_name} />
      </label>
      <label class="field">
        <span>Role</span>
        <select bind:value={newUser.role}>
          <option value={1}>User</option>
          <option value={0}>Admin</option>
        </select>
      </label>
      <div class="row">
        <label class="inline"><input type="checkbox" bind:checked={newUser.permissions.allow_direct_play} /> Direct Play</label>
        <label class="inline"><input type="checkbox" bind:checked={newUser.permissions.allow_transcoding} /> Transcoding</label>
        <label class="inline"><input type="checkbox" bind:checked={newUser.permissions.allow_download} /> Download</label>
        <label class="inline"><input type="checkbox" bind:checked={newUser.permissions.all_libraries} /> All Libraries</label>
      </div>
      {#if !newUser.permissions.all_libraries}
        <div class="row">
          {#each libraries as lib}
            <label class="inline">
              <input
                type="checkbox"
                checked={newUser.library_ids.includes(lib.id)}
                on:change={() => (newUser.library_ids = toggleID(newUser.library_ids, lib.id))}
              />
              {lib.name}
            </label>
          {/each}
        </div>
      {/if}
      <div>
        <button type="submit" class="primary">Create User</button>
      </div>
    </form>
  </details>
{:else if activeTab === 'invites'}
  <section class="panel">
    <h2>Generate Invite Link</h2>
    <form class="stack" on:submit={handleCreateInvite}>
      <div class="row">
        <label class="field">
          <span>Restrict Email (optional)</span>
          <input type="email" bind:value={inviteEmail} placeholder="friend@example.com" />
        </label>
        <label class="field">
          <span>Role</span>
          <select bind:value={inviteRole}>
            <option value={1}>User</option>
            <option value={0}>Admin</option>
          </select>
        </label>
      </div>
      <div class="row">
        <label class="field">
          <span>Max Uses</span>
          <input type="number" min="1" bind:value={inviteMaxUses} />
        </label>
        <label class="field">
          <span>Expires In Hours (0 = never)</span>
          <input type="number" min="0" bind:value={inviteExpiresHours} />
        </label>
      </div>
      <label class="inline">
        <input type="checkbox" bind:checked={inviteAllLibs} /> Grant access to all libraries
      </label>
      {#if !inviteAllLibs}
        <div class="row">
          {#each libraries as lib}
            <label class="inline">
              <input
                type="checkbox"
                checked={inviteLibIDs.includes(lib.id)}
                on:change={() => (inviteLibIDs = toggleID(inviteLibIDs, lib.id))}
              />
              {lib.name}
            </label>
          {/each}
        </div>
      {/if}
      <div>
        <button type="submit" class="primary">Create Invite</button>
      </div>
    </form>
  </section>

  <section class="panel">
    <h3>Active Invites</h3>
    {#if invites.length === 0}
      <p class="muted">No invites created.</p>
    {:else}
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Token / Signup Link</th>
              <th>Role</th>
              <th>Email</th>
              <th>Uses</th>
              <th>Expires</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            {#each invites as inv}
              <tr>
                <td>
                  <code>{inv.token}</code>
                  <div class="muted"><a href={`#/register?token=${encodeURIComponent(inv.token)}`}>#/register?token=...</a></div>
                </td>
                <td>{inv.role === 0 ? 'Admin' : 'User'}</td>
                <td>{inv.email || 'Any'}</td>
                <td>{inv.use_count} / {inv.max_uses}</td>
                <td>{inv.expires_at ? formatDate(inv.expires_at) : 'Never'}</td>
                <td class="row">
                  <button type="button" on:click={() => copyInviteUrl(inv.token)}>Copy Link</button>
                  <button type="button" class="danger" on:click={() => revokeInvite(inv.id)}>Revoke</button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </section>
{:else if activeTab === 'activity'}
  <section class="panel">
    <h2>Playback Stats (Last 30 Days)</h2>
    {#if stats}
      <div class="row" style="gap: 2rem; margin-bottom: 1rem;">
        <div><div class="muted">Total Plays</div><strong>{stats.total_plays}</strong></div>
        <div><div class="muted">Total Watch Time</div><strong>{formatDurationSeconds(stats.total_watch_seconds)}</strong></div>
        <div><div class="muted">Active Users</div><strong>{stats.active_users}</strong></div>
      </div>

      {#if stats.top_items?.length}
        <h4>Top Played Items</h4>
        <table>
          <thead>
            <tr><th>Title</th><th>Type</th><th>Plays</th><th>Total Time</th></tr>
          </thead>
          <tbody>
            {#each stats.top_items as ti}
              <tr>
                <td><a href={`#/item/${ti.item_id}`}>{ti.title}</a></td>
                <td>{ti.media_type}</td>
                <td>{ti.play_count}</td>
                <td>{formatDurationSeconds(ti.total_seconds)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}

      {#if stats.plays_by_user?.length}
        <h4 style="margin-top: 1rem;">Plays By User</h4>
        <table>
          <thead>
            <tr><th>User</th><th>Plays</th><th>Watch Time</th></tr>
          </thead>
          <tbody>
            {#each stats.plays_by_user as pu}
              <tr>
                <td>{pu.username}</td>
                <td>{pu.play_count}</td>
                <td>{formatDurationSeconds(pu.total_seconds)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
    {/if}
  </section>

  <section class="panel">
    <div class="row" style="justify-content: space-between;">
      <h2>Activity Logs ({activityTotal})</h2>
      <button type="button" on:click={loadActivityAndStats}>Refresh</button>
    </div>
    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Time</th>
            <th>Severity</th>
            <th>Event</th>
            <th>User</th>
            <th>Message</th>
          </tr>
        </thead>
        <tbody>
          {#each activity as log}
            <tr>
              <td>{formatDate(log.created_at)}</td>
              <td><span class="badge">{log.severity}</span></td>
              <td><code>{log.event_type}</code></td>
              <td>{log.username || (log.user_id ? `#${log.user_id}` : 'system')}</td>
              <td>{log.message}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <div class="row" style="margin-top: 0.75rem;">
      <button type="button" disabled={activityOffset === 0} on:click={() => changeActivityPage(-activityLimit)}>
        Previous
      </button>
      <span class="muted">
        {activityTotal === 0
          ? 'Showing 0 of 0'
          : `Showing ${activityOffset + 1}–${Math.min(activityOffset + activityLimit, activityTotal)} of ${activityTotal}`}
      </span>
      <button type="button" disabled={activityOffset + activityLimit >= activityTotal} on:click={() => changeActivityPage(activityLimit)}>
        Next
      </button>
    </div>
  </section>
{:else if activeTab === 'streams'}
  <section class="panel">
    <div class="row" style="justify-content: space-between;">
      <h2>Active Transcoding / Streaming Sessions</h2>
      <button type="button" on:click={loadStreamingSessions}>Refresh</button>
    </div>

    {#if streamingSessions.length === 0}
      <p class="muted">No active streaming sessions.</p>
    {:else}
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Session ID</th>
              <th>Media</th>
              <th>User</th>
              <th>Method</th>
              <th>Client / Device</th>
              <th>Started</th>
              <th>Last Access</th>
              <th>Action</th>
            </tr>
          </thead>
          <tbody>
            {#each streamingSessions as s}
              <tr>
                <td><code>{s.session_id}</code></td>
                <td><a href={`#/item/${s.media_id}`}>{s.media_title || `Item #${s.media_id}`}</a></td>
                <td>{s.username || `User #${s.user_id}`}</td>
                <td><span class="badge">{s.play_method}</span></td>
                <td>{s.client_name || '—'} / {s.device_id || '—'}</td>
                <td>{formatDate(s.started_at)}</td>
                <td>{formatDate(s.last_access_at)}</td>
                <td>
                  <button type="button" class="danger" on:click={() => killStream(s.session_id)}>Kill</button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </section>
{/if}
