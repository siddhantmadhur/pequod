<script>
  import { onMount } from 'svelte';
  import { api } from '../lib/api.js';
  import MediaCard from '../components/MediaCard.svelte';

  let libraries = [];
  let selectedLibraryId = '';
  let mediaTypeFilter = 'movie,series';
  let sortBy = 'title';
  let sortOrder = 'asc';
  let statusFilter = 'all'; // 'all' | 'favorite' | 'unplayed'
  let offset = 0;
  const limit = 24;

  let searchQuery = '';
  let searchResults = null;

  let continueWatching = [];
  let nextUp = [];
  let latest = [];
  let items = [];
  let totalItems = 0;

  // Collections & Playlists
  let viewSection = 'library'; // 'library' | 'collections' | 'playlists'
  let collections = [];
  let activeCollection = null;
  let newColName = '';
  let newColOverview = '';

  let playlists = [];
  let activePlaylist = null;
  let newPlName = '';

  let loading = false;
  let errMsg = '';
  let okMsg = '';

  async function loadHomeRails() {
    const libParam = selectedLibraryId ? Number(selectedLibraryId) : null;
    const [cw, nu, lat] = await Promise.all([
      api.getContinueWatching(12).catch(() => []),
      api.getNextUp(12).catch(() => []),
      api.getLatest(12, libParam).catch(() => [])
    ]);
    continueWatching = cw;
    nextUp = nu;
    latest = lat;
  }

  async function loadItems() {
    loading = true;
    errMsg = '';
    try {
      const params = {
        library_id: selectedLibraryId || undefined,
        media_type: mediaTypeFilter || undefined,
        sort_by: sortBy,
        sort_order: sortOrder,
        offset,
        limit
      };
      if (statusFilter === 'favorite') params.is_favorite = true;
      if (statusFilter === 'unplayed') params.is_played = false;

      const res = await api.queryItems(params);
      items = res.items;
      totalItems = res.total;
    } catch (err) {
      errMsg = err.message || 'Failed to load media items.';
    } finally {
      loading = false;
    }
  }

  async function loadCollections() {
    collections = await api.listCollections().catch(() => []);
  }

  async function loadPlaylists() {
    playlists = await api.listPlaylists().catch(() => []);
  }

  onMount(async () => {
    try {
      libraries = await api.listLibraries();
    } catch (err) {
      errMsg = err.message || 'Failed to load libraries.';
    }
    await Promise.all([loadHomeRails(), loadItems(), loadCollections(), loadPlaylists()]);
  });

  function selectLibrary(libId) {
    selectedLibraryId = libId;
    offset = 0;
    const found = libraries.find((l) => String(l.id) === String(libId));
    if (found?.media_type === 'movies') mediaTypeFilter = 'movie';
    else if (found?.media_type === 'series') mediaTypeFilter = 'series';
    else mediaTypeFilter = 'movie,series';

    loadHomeRails();
    loadItems();
  }

  async function handleSearch(e) {
    e.preventDefault();
    const q = searchQuery.trim();
    if (!q) {
      searchResults = null;
      return;
    }
    errMsg = '';
    try {
      const res = await api.searchItems(q, 36);
      searchResults = res.items;
    } catch (err) {
      errMsg = err.message || 'Search failed.';
    }
  }

  function clearSearch() {
    searchQuery = '';
    searchResults = null;
  }

  async function handleCreateCollection(e) {
    e.preventDefault();
    errMsg = '';
    try {
      await api.createCollection({ name: newColName.trim(), overview: newColOverview.trim() });
      newColName = '';
      newColOverview = '';
      await loadCollections();
      okMsg = 'Collection created.';
    } catch (err) {
      errMsg = err.message || 'Failed to create collection.';
    }
  }

  async function openCollection(id) {
    try {
      activeCollection = await api.getCollection(id);
    } catch (err) {
      errMsg = err.message;
    }
  }

  async function deleteCollection(id) {
    try {
      await api.deleteCollection(id);
      if (activeCollection?.collection?.id === id) activeCollection = null;
      await loadCollections();
    } catch (err) {
      errMsg = err.message;
    }
  }

  async function removeFromCollection(colId, itemId) {
    try {
      await api.removeCollectionItems(colId, [itemId]);
      await openCollection(colId);
    } catch (err) {
      errMsg = err.message;
    }
  }

  async function handleCreatePlaylist(e) {
    e.preventDefault();
    errMsg = '';
    try {
      await api.createPlaylist({ name: newPlName.trim(), media_type: 'video' });
      newPlName = '';
      await loadPlaylists();
      okMsg = 'Playlist created.';
    } catch (err) {
      errMsg = err.message || 'Failed to create playlist.';
    }
  }

  async function openPlaylist(id) {
    try {
      activePlaylist = await api.getPlaylist(id);
    } catch (err) {
      errMsg = err.message;
    }
  }

  async function deletePlaylist(id) {
    try {
      await api.deletePlaylist(id);
      if (activePlaylist?.playlist?.id === id) activePlaylist = null;
      await loadPlaylists();
    } catch (err) {
      errMsg = err.message;
    }
  }

  async function removeFromPlaylist(plId, itemId) {
    try {
      await api.removePlaylistItems(plId, [itemId]);
      await openPlaylist(plId);
    } catch (err) {
      errMsg = err.message;
    }
  }
</script>

<h1>Media Browser</h1>

{#if errMsg}<div class="notice error">{errMsg}</div>{/if}
{#if okMsg}<div class="notice ok">{okMsg}</div>{/if}

<section class="panel">
  <form class="row" on:submit={handleSearch} style="margin-bottom: 0.75rem;">
    <input
      type="search"
      bind:value={searchQuery}
      placeholder="Search movies, shows, episodes..."
      style="flex: 1; min-width: 240px;"
    />
    <button type="submit" class="primary">Search</button>
    {#if searchResults !== null}
      <button type="button" on:click={clearSearch}>Clear</button>
    {/if}
  </form>

  <div class="tabs" style="margin-bottom: 0; border-bottom: none; padding-bottom: 0;">
    <button
      type="button"
      class:active={viewSection === 'library' && selectedLibraryId === ''}
      on:click={() => { viewSection = 'library'; selectLibrary(''); }}
    >
      All Libraries
    </button>
    {#each libraries as lib}
      <button
        type="button"
        class:active={viewSection === 'library' && String(selectedLibraryId) === String(lib.id)}
        on:click={() => { viewSection = 'library'; selectLibrary(String(lib.id)); }}
      >
        {lib.name} ({lib.media_type})
      </button>
    {/each}
    <button
      type="button"
      class:active={viewSection === 'collections'}
      on:click={() => { viewSection = 'collections'; loadCollections(); }}
    >
      Collections ({collections.length})
    </button>
    <button
      type="button"
      class:active={viewSection === 'playlists'}
      on:click={() => { viewSection = 'playlists'; loadPlaylists(); }}
    >
      Playlists ({playlists.length})
    </button>
  </div>
</section>

{#if searchResults !== null}
  <section class="panel">
    <h2>Search Results ({searchResults.length})</h2>
    {#if searchResults.length === 0}
      <p class="muted">No items matched "{searchQuery}".</p>
    {:else}
      <div class="media-grid">
        {#each searchResults as item (item.id)}
          <MediaCard {item} />
        {/each}
      </div>
    {/if}
  </section>
{:else if viewSection === 'collections'}
  <section class="panel">
    <h2>Collections</h2>
    <form class="row" on:submit={handleCreateCollection} style="margin-bottom: 0.75rem;">
      <input type="text" bind:value={newColName} placeholder="Collection name" required />
      <input type="text" bind:value={newColOverview} placeholder="Overview (optional)" />
      <button type="submit" class="primary">Create Collection</button>
    </form>

    {#if collections.length === 0}
      <p class="muted">No collections yet. Open any movie or series to add it to a collection.</p>
    {:else}
      <div class="row">
        {#each collections as col}
          <div class="row" style="border: 1px solid var(--border); padding: 0.4rem 0.6rem; border-radius: 4px;">
            <button type="button" on:click={() => openCollection(col.id)}>{col.name}</button>
            <button type="button" class="danger" on:click={() => deleteCollection(col.id)}>×</button>
          </div>
        {/each}
      </div>
    {/if}

    {#if activeCollection}
      <div style="margin-top: 1rem;">
        <h3>{activeCollection.collection?.name}</h3>
        {#if activeCollection.collection?.overview}
          <p class="muted">{activeCollection.collection.overview}</p>
        {/if}
        {#if !activeCollection.items?.length}
          <p class="muted">No items in this collection.</p>
        {:else}
          <div class="media-grid">
            {#each activeCollection.items as item (item.id)}
              <div>
                <MediaCard {item} />
                <button
                  type="button"
                  class="danger"
                  style="width: 100%; margin-top: 0.25rem;"
                  on:click={() => removeFromCollection(activeCollection.collection.id, item.id)}
                >
                  Remove
                </button>
              </div>
            {/each}
          </div>
        {/if}
      </div>
    {/if}
  </section>
{:else if viewSection === 'playlists'}
  <section class="panel">
    <h2>Playlists</h2>
    <form class="row" on:submit={handleCreatePlaylist} style="margin-bottom: 0.75rem;">
      <input type="text" bind:value={newPlName} placeholder="Playlist name" required />
      <button type="submit" class="primary">Create Playlist</button>
    </form>

    {#if playlists.length === 0}
      <p class="muted">No playlists yet.</p>
    {:else}
      <div class="row">
        {#each playlists as pl}
          <div class="row" style="border: 1px solid var(--border); padding: 0.4rem 0.6rem; border-radius: 4px;">
            <button type="button" on:click={() => openPlaylist(pl.id)}>{pl.name}</button>
            <button type="button" class="danger" on:click={() => deletePlaylist(pl.id)}>×</button>
          </div>
        {/each}
      </div>
    {/if}

    {#if activePlaylist}
      <div style="margin-top: 1rem;">
        <h3>{activePlaylist.playlist?.name}</h3>
        {#if !activePlaylist.items?.length}
          <p class="muted">No items in this playlist.</p>
        {:else}
          <div class="media-grid">
            {#each activePlaylist.items as item (item.id)}
              <div>
                <MediaCard {item} />
                <button
                  type="button"
                  class="danger"
                  style="width: 100%; margin-top: 0.25rem;"
                  on:click={() => removeFromPlaylist(activePlaylist.playlist.id, item.id)}
                >
                  Remove
                </button>
              </div>
            {/each}
          </div>
        {/if}
      </div>
    {/if}
  </section>
{:else}
  {#if !selectedLibraryId && continueWatching.length > 0}
    <section class="panel">
      <h2>Continue Watching</h2>
      <div class="media-grid">
        {#each continueWatching as item (item.id)}
          <MediaCard {item} wide={true} />
        {/each}
      </div>
    </section>
  {/if}

  {#if !selectedLibraryId && nextUp.length > 0}
    <section class="panel">
      <h2>Next Up</h2>
      <div class="media-grid">
        {#each nextUp as item (item.id)}
          <MediaCard {item} wide={true} />
        {/each}
      </div>
    </section>
  {/if}

  {#if latest.length > 0}
    <section class="panel">
      <h2>Latest Added</h2>
      <div class="media-grid">
        {#each latest as item (item.id)}
          <MediaCard {item} />
        {/each}
      </div>
    </section>
  {/if}

  <section class="panel">
    <div class="row" style="justify-content: space-between; margin-bottom: 0.5rem;">
      <h2 style="margin: 0;">Catalog ({totalItems})</h2>
      <div class="row">
        <select bind:value={mediaTypeFilter} on:change={() => { offset = 0; loadItems(); }}>
          <option value="movie,series">Movies &amp; Series</option>
          <option value="movie">Movies</option>
          <option value="series">Series</option>
          <option value="episode">Episodes</option>
        </select>
        <select bind:value={statusFilter} on:change={() => { offset = 0; loadItems(); }}>
          <option value="all">All</option>
          <option value="unplayed">Unplayed</option>
          <option value="favorite">Favorites</option>
        </select>
        <select bind:value={sortBy} on:change={() => { offset = 0; loadItems(); }}>
          <option value="title">Title</option>
          <option value="date_added">Date Added</option>
          <option value="release_date">Release Date</option>
          <option value="rating">Rating</option>
        </select>
        <select bind:value={sortOrder} on:change={() => { offset = 0; loadItems(); }}>
          <option value="asc">Asc</option>
          <option value="desc">Desc</option>
        </select>
      </div>
    </div>

    {#if loading}
      <p class="muted">Loading catalog...</p>
    {:else if items.length === 0}
      <p class="muted">No media items found. Add and scan a library in the Admin dashboard.</p>
    {:else}
      <div class="media-grid">
        {#each items as item (item.id)}
          <MediaCard {item} />
        {/each}
      </div>

      <div class="row" style="margin-top: 1rem;">
        <button type="button" disabled={offset === 0} on:click={() => { offset = Math.max(0, offset - limit); loadItems(); }}>
          Previous
        </button>
        <span class="muted">
          Showing {offset + 1}–{Math.min(offset + limit, totalItems)} of {totalItems}
        </span>
        <button type="button" disabled={offset + limit >= totalItems} on:click={() => { offset += limit; loadItems(); }}>
          Next
        </button>
      </div>
    {/if}
  </section>
{/if}
