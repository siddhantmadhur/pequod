<script>
  import { createEventDispatcher, onMount } from 'svelte';
  import { api } from '../lib/api.js';

  export let value = '';
  export let label = 'Directory Path';

  const dispatch = createEventDispatcher();
  let browsing = false;
  let currentDir = value || '/';
  let folders = [];
  let loading = false;
  let errMsg = '';

  async function loadDir(dir) {
    loading = true;
    errMsg = '';
    try {
      const res = await api.listFolders(dir);
      folders = Array.isArray(res) ? res : [];
      currentDir = dir || '/';
    } catch (err) {
      errMsg = err.message || 'Failed to list folders';
    } finally {
      loading = false;
    }
  }

  function openBrowser() {
    browsing = !browsing;
    if (browsing) {
      loadDir(value || '/');
    }
  }

  function selectPath(p) {
    value = p;
    currentDir = p;
    dispatch('select', p);
  }

  function goParent() {
    if (!currentDir || currentDir === '/') return;
    const parts = currentDir.replace(/\/+$/, '').split('/');
    parts.pop();
    const parent = parts.length <= 1 ? '/' : parts.join('/');
    loadDir(parent);
  }

  onMount(() => {
    if (value) currentDir = value;
  });
</script>

<div class="folder-picker">
  <label class="field">
    <span>{label}</span>
    <div class="row">
      <input type="text" bind:value placeholder="/media/movies" style="flex: 1; min-width: 220px;" />
      <button type="button" on:click={openBrowser}>
        {browsing ? 'Hide Browser' : 'Browse Server Folders'}
      </button>
    </div>
  </label>

  {#if browsing}
    <div class="panel" style="margin-top: 0.5rem; padding: 0.75rem; border: 1px solid var(--border); border-radius: 4px;">
      <div class="row" style="justify-content: space-between; margin-bottom: 0.5rem;">
        <span class="mono">{currentDir}</span>
        <div class="row">
          <button type="button" on:click={goParent} disabled={loading || currentDir === '/'}>Up (..)</button>
          <button type="button" class="primary" on:click={() => { selectPath(currentDir); browsing = false; }}>
            Use This Folder
          </button>
        </div>
      </div>

      {#if errMsg}
        <div class="notice error">{errMsg}</div>
      {/if}

      {#if loading}
        <p class="muted">Loading folders...</p>
      {:else if folders.length === 0}
        <p class="muted">No subdirectories found.</p>
      {:else}
        <ul style="list-style: none; padding: 0; margin: 0; max-height: 220px; overflow-y: auto;">
          {#each folders as f}
            <li class="row" style="justify-content: space-between; padding: 0.2rem 0; border-bottom: 1px solid var(--border);">
              <button
                type="button"
                style="border: none; background: transparent; padding: 0.15rem 0; text-align: left;"
                on:click={() => loadDir(f.path)}
              >
                📁 {f.name}
              </button>
              <button type="button" on:click={() => { selectPath(f.path); browsing = false; }}>
                Select
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/if}
</div>
