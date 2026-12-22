<script>
  import { imageUrl } from '../lib/api.js';
  import { formatDurationTicks, ticksToSeconds } from '../lib/format.js';

  export let item;
  export let wide = false;

  let imgFailed = false;

  $: progressPct =
    item?.user_state?.position_ticks && item?.runtime_ticks
      ? Math.min(100, Math.round((item.user_state.position_ticks / item.runtime_ticks) * 100))
      : 0;
  $: isPlayable = item?.media_type === 'movie' || item?.media_type === 'episode';
</script>

<article class="media-card" class:wide={wide}>
  <a href={`#/item/${item.id}`} style="text-decoration: none; color: inherit;">
    {#if !imgFailed}
      <img
        src={imageUrl(item.id, wide ? 'thumb' : 'primary', { maxWidth: wide ? 480 : 320 })}
        alt={item.title}
        loading="lazy"
        on:error={() => { imgFailed = true; }}
      />
    {:else}
      <div
        style="width: 100%; aspect-ratio: {wide ? '16 / 9' : '2 / 3'}; display: flex; align-items: center; justify-content: center; background: var(--bg); color: var(--muted); padding: 0.5rem; text-align: center;"
      >
        {item.media_type}
      </div>
    {/if}
  </a>

  <div class="media-card-body">
    <a href={`#/item/${item.id}`}><strong>{item.title}</strong></a>
    {#if item.series_name}
      <span class="muted">
        {item.series_name}
        {#if item.season_number || item.episode_number}
          — S{String(item.season_number || 0).padStart(2, '0')}E{String(item.episode_number || 0).padStart(2, '0')}
        {/if}
      </span>
    {:else if item.year}
      <span class="muted">{item.year}</span>
    {/if}

    <div class="row" style="gap: 0.35rem; margin-top: auto; padding-top: 0.25rem;">
      {#if item.user_state?.played}
        <span class="badge">Played</span>
      {/if}
      {#if item.user_state?.is_favorite}
        <span class="badge">★ Fav</span>
      {/if}
      {#if progressPct > 0}
        <span class="badge">{progressPct}%</span>
      {/if}
      {#if item.runtime_ticks}
        <span class="muted">{formatDurationTicks(item.runtime_ticks)}</span>
      {/if}
    </div>

    {#if isPlayable}
      <div class="row" style="margin-top: 0.25rem;">
        <a class="btn primary" href={`#/play/${item.id}`}>
          {ticksToSeconds(item.user_state?.position_ticks) > 5 ? 'Resume' : 'Play'}
        </a>
        <a class="btn" href={`#/item/${item.id}`}>Details</a>
      </div>
    {/if}
  </div>
</article>
