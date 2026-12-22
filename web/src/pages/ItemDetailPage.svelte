<script>
  import { api, imageUrl } from '../lib/api.js';
  import { formatBytes, formatDurationTicks, ticksToSeconds } from '../lib/format.js';
  import { route } from '../lib/router.js';
  import MediaCard from '../components/MediaCard.svelte';

  let item = null;
  let children = [];
  let nextUp = [];
  let collections = [];
  let playlists = [];
  let selectedColId = '';
  let selectedPlId = '';

  let loading = true;
  let errMsg = '';
  let okMsg = '';

  $: itemId = $route.path.match(/^\/item\/([^/]+)$/)?.[1];

  async function loadItem(id) {
    if (!id) return;
    loading = true;
    errMsg = '';
    okMsg = '';
    item = null;
    children = [];
    nextUp = [];
    try {
      const data = await api.getItem(id);
      item = data;
      if (data.media_type === 'series' || data.media_type === 'season') {
        children = await api.getItemChildren(id).catch(() => []);
      }
      if (data.media_type === 'series') {
        nextUp = await api.getNextUp(6, id).catch(() => []);
      }
      [collections, playlists] = await Promise.all([
        api.listCollections().catch(() => []),
        api.listPlaylists().catch(() => [])
      ]);
      if (collections.length && !selectedColId) selectedColId = String(collections[0].id);
      if (playlists.length && !selectedPlId) selectedPlId = String(playlists[0].id);
    } catch (err) {
      errMsg = err.message || 'Failed to load item.';
    } finally {
      loading = false;
    }
  }

  $: if (itemId) loadItem(itemId);

  async function togglePlayed() {
    if (!item) return;
    try {
      const state = await api.setPlayed(item.id, !item.user_state?.played);
      item = { ...item, user_state: state };
    } catch (err) {
      errMsg = err.message;
    }
  }

  async function toggleFavorite() {
    if (!item) return;
    try {
      const state = await api.setFavorite(item.id, !item.user_state?.is_favorite);
      item = { ...item, user_state: state };
    } catch (err) {
      errMsg = err.message;
    }
  }

  async function addToCollection() {
    if (!item || !selectedColId) return;
    try {
      await api.addCollectionItems(selectedColId, [item.id]);
      okMsg = 'Added to collection.';
    } catch (err) {
      errMsg = err.message;
    }
  }

  async function addToPlaylist() {
    if (!item || !selectedPlId) return;
    try {
      await api.addPlaylistItems(selectedPlId, [item.id]);
      okMsg = 'Added to playlist.';
    } catch (err) {
      errMsg = err.message;
    }
  }
</script>

<p><a href="#/browse">← Back to Browse</a></p>

{#if errMsg}<div class="notice error">{errMsg}</div>{/if}
{#if okMsg}<div class="notice ok">{okMsg}</div>{/if}

{#if loading}
  <p class="muted">Loading item...</p>
{:else if item}
  <section class="panel">
    <div class="row" style="align-items: flex-start; gap: 1.5rem;">
      <img
        src={imageUrl(item.id, 'primary', { maxWidth: 400 })}
        alt={item.title}
        style="width: 200px; border-radius: 6px; background: #222;"
        on:error={(e) => (e.currentTarget.style.display = 'none')}
      />

      <div style="flex: 1; min-width: 260px;">
        <div class="muted">
          <span class="badge">{item.media_type}</span>
          {#if item.series_name && item.series_id}
            <a href={`#/item/${item.series_id}`}>{item.series_name}</a>
          {:else if item.parent_id && item.media_type === 'episode'}
            <a href={`#/item/${item.parent_id}`}>Season</a>
          {/if}
          {#if item.season_number || item.episode_number}
            — S{String(item.season_number || 0).padStart(2, '0')}E{String(item.episode_number || 0).padStart(2, '0')}
          {/if}
        </div>

        <h1>{item.title}</h1>

        <p class="muted">
          {#if item.year}{item.year} • {/if}
          {#if item.official_rating}{item.official_rating} • {/if}
          {#if item.community_rating}★ {item.community_rating.toFixed(1)} • {/if}
          {#if item.runtime_ticks}{formatDurationTicks(item.runtime_ticks)}{/if}
        </p>

        {#if item.tagline}
          <p><em>{item.tagline}</em></p>
        {/if}
        {#if item.overview}
          <p>{item.overview}</p>
        {/if}

        {#if item.genres?.length}
          <p class="muted">Genres: {item.genres.join(', ')}</p>
        {/if}

        <div class="row" style="margin-top: 0.75rem;">
          {#if item.media_type === 'movie' || item.media_type === 'episode'}
            <a class="btn primary" href={`#/play/${item.id}`}>
              {ticksToSeconds(item.user_state?.position_ticks) > 5 ? 'Resume' : 'Play'}
            </a>
            <a class="btn" href={`#/play/${item.id}?mode=direct`}>Direct Play</a>
            <a class="btn" href={`#/play/${item.id}?mode=hls`}>HLS Transcode</a>
          {/if}
          <button type="button" on:click={togglePlayed}>
            {item.user_state?.played ? 'Mark Unplayed' : 'Mark Played'}
          </button>
          <button type="button" on:click={toggleFavorite}>
            {item.user_state?.is_favorite ? '★ Favorited' : '☆ Favorite'}
          </button>
        </div>

        {#if collections.length > 0 || playlists.length > 0}
          <div class="row" style="margin-top: 0.75rem;">
            {#if collections.length > 0}
              <select bind:value={selectedColId}>
                {#each collections as c}
                  <option value={String(c.id)}>{c.name}</option>
                {/each}
              </select>
              <button type="button" on:click={addToCollection}>+ Collection</button>
            {/if}
            {#if playlists.length > 0}
              <select bind:value={selectedPlId}>
                {#each playlists as p}
                  <option value={String(p.id)}>{p.name}</option>
                {/each}
              </select>
              <button type="button" on:click={addToPlaylist}>+ Playlist</button>
            {/if}
          </div>
        {/if}
      </div>
    </div>
  </section>

  {#if nextUp.length > 0}
    <section class="panel">
      <h3>Next Up</h3>
      <div class="media-grid">
        {#each nextUp as ep (ep.id)}
          <MediaCard item={ep} wide={true} />
        {/each}
      </div>
    </section>
  {/if}

  {#if children.length > 0}
    <section class="panel">
      <h3>{item.media_type === 'series' ? 'Seasons' : 'Episodes'} ({children.length})</h3>
      <div class="media-grid">
        {#each children as child (child.id)}
          <MediaCard item={child} wide={child.media_type === 'episode'} />
        {/each}
      </div>
    </section>
  {/if}

  {#if item.streams?.length}
    <details>
      <summary>Media Streams &amp; File Info</summary>
      <p class="muted" style="margin-top: 0.5rem;">
        Container: <code>{item.container || '—'}</code> |
        Size: {formatBytes(item.file_size)} |
        Path: <code>{item.file_path || '—'}</code>
      </p>
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>#</th>
              <th>Type</th>
              <th>Codec</th>
              <th>Language</th>
              <th>Title</th>
              <th>Details</th>
            </tr>
          </thead>
          <tbody>
            {#each item.streams as st}
              <tr>
                <td>{st.stream_index}</td>
                <td><span class="badge">{st.stream_type}</span></td>
                <td><code>{st.codec}</code></td>
                <td>{st.language || '—'}</td>
                <td>{st.title || '—'}</td>
                <td class="muted">
                  {#if st.width}{st.width}x{st.height}{/if}
                  {#if st.channels}{st.channels}ch{/if}
                  {#if st.is_external}External{/if}
                  {#if st.is_default}Default{/if}
                  {#if st.is_forced}Forced{/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </details>
  {/if}
{/if}
