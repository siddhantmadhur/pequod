<script>
  import { onMount } from 'svelte';
  import { api } from '../lib/api.js';
  import { loadCurrentUser, loadServerInfo, serverInfo } from '../lib/store.js';
  import { navigate } from '../lib/router.js';
  import FolderPicker from '../components/FolderPicker.svelte';

  let step = 1; // 1 = initial admin + optional first library, 2 = optional extra libraries / finish
  let username = '';
  let password = '';
  let confirmPassword = '';

  let includeLibrary = true;
  let libName = 'Movies';
  let libType = 'movies';
  let libPath = '';
  let libDesc = '';

  let extraName = '';
  let extraType = 'series';
  let extraPath = '';
  let extraDesc = '';
  let addedLibraries = [];

  let finishImmediately = true;
  let busy = false;
  let errMsg = '';
  let okMsg = '';

  onMount(async () => {
    const info = $serverInfo || (await loadServerInfo().catch(() => null));
    if (info?.finished_wizard) {
      navigate('/login');
    }
  });

  async function handleSetup(e) {
    e.preventDefault();
    errMsg = '';
    okMsg = '';

    if (!username.trim()) {
      errMsg = 'Username is required.';
      return;
    }
    if (password.length < 6) {
      errMsg = 'Password must be at least 6 characters.';
      return;
    }
    if (password !== confirmPassword) {
      errMsg = 'Passwords do not match.';
      return;
    }
    if (includeLibrary && (!libName.trim() || !libPath.trim())) {
      errMsg = 'Library name and folder path are required when adding an initial library.';
      return;
    }

    busy = true;
    try {
      const payload = {
        username: username.trim(),
        password
      };
      if (includeLibrary) {
        payload.library = {
          name: libName.trim(),
          path: libPath.trim(),
          media_type: libType,
          description: libDesc.trim()
        };
      }
      const res = await api.wizardSetup(payload);
      if (res?.library) {
        addedLibraries = [res.library];
      }
      await loadCurrentUser();

      if (finishImmediately) {
        await api.wizardFinish();
        await loadServerInfo();
        navigate('/browse');
        return;
      }

      okMsg = 'Admin account created. Add more libraries or finish setup.';
      step = 2;
    } catch (err) {
      errMsg = err.message || 'Wizard setup failed.';
    } finally {
      busy = false;
    }
  }

  async function handleAddExtraLibrary(e) {
    e.preventDefault();
    errMsg = '';
    okMsg = '';
    if (!extraName.trim() || !extraPath.trim()) {
      errMsg = 'Library name and path are required.';
      return;
    }
    busy = true;
    try {
      const lib = await api.createLibrary({
        name: extraName.trim(),
        path: extraPath.trim(),
        media_type: extraType,
        description: extraDesc.trim()
      });
      addedLibraries = [...addedLibraries, lib || { name: extraName, path: extraPath, media_type: extraType }];
      extraName = '';
      extraPath = '';
      extraDesc = '';
      okMsg = 'Library added.';
    } catch (err) {
      errMsg = err.message || 'Failed to add library.';
    } finally {
      busy = false;
    }
  }

  async function handleFinish() {
    busy = true;
    errMsg = '';
    try {
      await api.wizardFinish();
      await loadServerInfo();
      await loadCurrentUser();
      navigate('/browse');
    } catch (err) {
      errMsg = err.message || 'Failed to finish setup.';
    } finally {
      busy = false;
    }
  }
</script>

<h1>Initial Server Setup</h1>
<p class="muted">Create your administrator account and configure your first media library.</p>

{#if errMsg}
  <div class="notice error">{errMsg}</div>
{/if}
{#if okMsg}
  <div class="notice ok">{okMsg}</div>
{/if}

{#if step === 1}
  <section class="panel">
    <form class="stack" on:submit={handleSetup}>
      <h3>1. Administrator Account</h3>
      <label class="field">
        <span>Admin Username</span>
        <input type="text" bind:value={username} required autocomplete="username" />
      </label>
      <label class="field">
        <span>Password</span>
        <input type="password" bind:value={password} required autocomplete="new-password" />
      </label>
      <label class="field">
        <span>Confirm Password</span>
        <input type="password" bind:value={confirmPassword} required autocomplete="new-password" />
      </label>

      <h3>2. First Media Library (Optional)</h3>
      <label class="inline">
        <input type="checkbox" bind:checked={includeLibrary} />
        <span>Add an initial media library now</span>
      </label>

      {#if includeLibrary}
        <label class="field">
          <span>Library Name</span>
          <input type="text" bind:value={libName} placeholder="Movies" />
        </label>
        <label class="field">
          <span>Media Type</span>
          <select bind:value={libType}>
            <option value="movies">Movies</option>
            <option value="series">TV Series</option>
          </select>
        </label>
        <FolderPicker bind:value={libPath} label="Library Folder Path" />
        <label class="field">
          <span>Description (optional)</span>
          <input type="text" bind:value={libDesc} placeholder="4K & HD Movies" />
        </label>
      {/if}

      <label class="inline">
        <input type="checkbox" bind:checked={finishImmediately} />
        <span>Finish setup immediately after creating admin</span>
      </label>

      <div class="row">
        <button type="submit" class="primary" disabled={busy}>
          {busy ? 'Setting up...' : finishImmediately ? 'Create Admin & Finish Setup' : 'Create Admin & Continue'}
        </button>
      </div>
    </form>
  </section>
{:else}
  <section class="panel">
    <h3>Added Libraries</h3>
    {#if addedLibraries.length === 0}
      <p class="muted">No libraries added yet.</p>
    {:else}
      <ul>
        {#each addedLibraries as lib}
          <li><strong>{lib.name}</strong> ({lib.media_type}) — <code>{lib.path}</code></li>
        {/each}
      </ul>
    {/if}

    <form class="stack" on:submit={handleAddExtraLibrary} style="margin-top: 1rem;">
      <h4>Add Another Library</h4>
      <label class="field">
        <span>Library Name</span>
        <input type="text" bind:value={extraName} placeholder="TV Shows" />
      </label>
      <label class="field">
        <span>Media Type</span>
        <select bind:value={extraType}>
          <option value="movies">Movies</option>
          <option value="series">TV Series</option>
        </select>
      </label>
      <FolderPicker bind:value={extraPath} label="Library Folder Path" />
      <label class="field">
        <span>Description (optional)</span>
        <input type="text" bind:value={extraDesc} />
      </label>
      <div class="row">
        <button type="submit" disabled={busy}>Add Library</button>
        <button type="button" class="primary" on:click={handleFinish} disabled={busy}>
          Finish Setup
        </button>
      </div>
    </form>
  </section>
{/if}
