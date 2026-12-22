<script>
  import { onDestroy } from 'svelte';
  import Hls from 'hls.js';
  import { api, getAccessToken, subtitleUrl, withStreamToken } from '../lib/api.js';
  import { formatDurationSeconds, secondsToTicks, ticksToSeconds } from '../lib/format.js';
  import { route } from '../lib/router.js';

  let item = null;
  let playbackInfo = null;
  let videoEl = null;
  let hlsInstance = null;

  let playMode = 'auto'; // 'auto' | 'direct' | 'hls' | 'remux'
  let maxBitrate = 0; // 0 = unlimited
  let selectedAudioIndex = '';
  let selectedSubtitleIndex = ''; // '' = off
  let activeSessionId = '';

  let loading = false;
  let errMsg = '';
  let statusMsg = '';
  let progressTimer = null;

  $: itemId = $route.path.match(/^\/play\/([^/]+)$/)?.[1];
  $: queryMode = $route.params.get('mode');

  const IMAGE_SUB_CODECS = new Set(['hdmv_pgs_subtitle', 'dvd_subtitle', 'pgssub', 'vobsub', 'dvb_subtitle']);

  function isImageSubtitle(stream) {
    return stream && IMAGE_SUB_CODECS.has((stream.codec || '').toLowerCase());
  }

  $: audioStreams = (item?.streams || []).filter((s) => s.stream_type === 'audio');
  $: subtitleStreams = (item?.streams || []).filter((s) => s.stream_type === 'subtitle');
  $: textSubtitleStreams = subtitleStreams.filter((s) => !isImageSubtitle(s));

  async function cleanupPlayer() {
    if (progressTimer) {
      clearInterval(progressTimer);
      progressTimer = null;
    }
    if (hlsInstance) {
      hlsInstance.destroy();
      hlsInstance = null;
    }
    if (videoEl) {
      videoEl.pause();
      videoEl.removeAttribute('src');
      videoEl.load();
    }
    if (activeSessionId) {
      const sid = activeSessionId;
      activeSessionId = '';
      await api.stopStreamingSession(sid).catch(() => {});
    }
  }

  async function reportCurrentProgress() {
    if (!item || !videoEl || Number.isNaN(videoEl.currentTime)) return;
    const ticks = secondsToTicks(videoEl.currentTime);
    await api.updateProgress(item.id, ticks).catch(() => {});
  }

  async function startPlayback(startSec = null) {
    if (!item) return;
    loading = true;
    errMsg = '';
    statusMsg = '';

    await cleanupPlayer();

    const resumeSec = startSec !== null ? Math.floor(startSec) : ticksToSeconds(item.user_state?.position_ticks);
    const chosenSub = subtitleStreams.find((s) => String(s.stream_index) === String(selectedSubtitleIndex));
    const burnInSub = isImageSubtitle(chosenSub);

    const req = {
      playback_seconds: resumeSec,
      device_id: 'pequod-web',
      client_name: 'Pequod Web',
      device_name: navigator.userAgent.slice(0, 50) || 'Browser',
      supported_containers: ['mp4', 'webm', 'm4v', 'mov'],
      supported_video: ['h264', 'vp8', 'vp9', 'av1'],
      supported_audio: ['aac', 'mp3', 'opus', 'flac', 'vorbis']
    };

    if (playMode === 'direct') {
      req.play_method = 'DirectPlay';
      req.direct_play = true;
    } else if (playMode === 'hls') {
      req.play_method = 'Transcode';
      req.direct_play = false;
    } else if (playMode === 'remux') {
      req.play_method = 'Remux';
      req.direct_play = false;
    }

    if (Number(maxBitrate) > 0) {
      req.max_bitrate = Number(maxBitrate);
    }
    if (selectedAudioIndex !== '') {
      req.audio_stream_index = Number(selectedAudioIndex);
    }
    if (burnInSub) {
      req.subtitle_stream_index = chosenSub.stream_index;
    }

    try {
      const info = await api.getPlaybackInfo(item.id, req);
      playbackInfo = info;
      activeSessionId = info.session_id || '';
      statusMsg = `Playback mode: ${info.play_method}`;

      // Wait a tick for <video> element binding
      await new Promise((r) => setTimeout(r, 20));
      if (!videoEl) return;

      if (info.play_method === 'DirectPlay') {
        const directSrc = withStreamToken(info.direct_stream_url || info.stream_url);
        videoEl.src = directSrc;
        if (resumeSec > 0) {
          videoEl.addEventListener(
            'loadedmetadata',
            () => {
              if (resumeSec < (videoEl.duration || Infinity)) {
                videoEl.currentTime = resumeSec;
              }
            },
            { once: true }
          );
        }
        await videoEl.play().catch(() => {});
      } else {
        const hlsSrc = withStreamToken(info.stream_url);
        if (Hls.isSupported()) {
          hlsInstance = new Hls({
            xhrSetup: (xhr) => {
              const token = getAccessToken();
              if (token) xhr.setRequestHeader('Authorization', `Bearer ${token}`);
            }
          });
          hlsInstance.loadSource(hlsSrc);
          hlsInstance.attachMedia(videoEl);
          hlsInstance.on(Hls.Events.MANIFEST_PARSED, () => {
            videoEl.play().catch(() => {});
          });
          hlsInstance.on(Hls.Events.ERROR, (_, data) => {
            if (data.fatal) {
              errMsg = `HLS error: ${data.type} / ${data.details}`;
            }
          });
        } else if (videoEl.canPlayType('application/vnd.apple.mpegurl')) {
          videoEl.src = hlsSrc;
          await videoEl.play().catch(() => {});
        } else {
          errMsg = 'HLS playback is not supported in this browser.';
        }
      }

      syncTextTracks();
      progressTimer = setInterval(reportCurrentProgress, 10000);
    } catch (err) {
      errMsg = err.message || 'Failed to start playback.';
    } finally {
      loading = false;
    }
  }

  function syncTextTracks() {
    if (!videoEl) return;
    const tracks = videoEl.textTracks;
    for (let i = 0; i < tracks.length; i++) {
      const t = tracks[i];
      const match = selectedSubtitleIndex !== '' && t.id === `sub-${selectedSubtitleIndex}`;
      t.mode = match ? 'showing' : 'disabled';
    }
  }

  async function handleSubtitleChange() {
    const chosen = subtitleStreams.find((s) => String(s.stream_index) === String(selectedSubtitleIndex));
    if (isImageSubtitle(chosen)) {
      await startPlayback(videoEl?.currentTime ?? 0);
      return;
    }
    syncTextTracks();
  }

  async function togglePlayed() {
    if (!item) return;
    const state = await api.setPlayed(item.id, !item.user_state?.played);
    item = { ...item, user_state: state };
  }

  async function toggleFavorite() {
    if (!item) return;
    const state = await api.setFavorite(item.id, !item.user_state?.is_favorite);
    item = { ...item, user_state: state };
  }

  async function loadAndPlay(id) {
    if (!id) return;
    errMsg = '';
    if (queryMode === 'direct' || queryMode === 'hls' || queryMode === 'remux') {
      playMode = queryMode;
    } else {
      playMode = 'auto';
    }
    try {
      item = await api.getItem(id);
      const defSub = (item.streams || []).find((s) => s.stream_type === 'subtitle' && s.is_default && !isImageSubtitle(s));
      selectedSubtitleIndex = defSub ? String(defSub.stream_index) : '';
      await startPlayback();
    } catch (err) {
      errMsg = err.message || 'Failed to load media item.';
    }
  }

  $: if (itemId) loadAndPlay(itemId);

  onDestroy(async () => {
    await reportCurrentProgress();
    await cleanupPlayer();
  });
</script>

<p>
  <a href={item ? `#/item/${item.id}` : '#/browse'}>← Back to Item</a>
  | <a href="#/browse">Browse</a>
</p>

{#if item}
  <h1>
    {item.title}
    {#if item.series_name}
      <span class="muted">({item.series_name} S{String(item.season_number || 0).padStart(2, '0')}E{String(item.episode_number || 0).padStart(2, '0')})</span>
    {/if}
  </h1>
{/if}

{#if errMsg}<div class="notice error">{errMsg}</div>{/if}
{#if statusMsg}<div class="notice ok">{statusMsg}</div>{/if}

<section class="panel">
  <!-- svelte-ignore a11y-media-has-caption -->
  <video
    bind:this={videoEl}
    controls
    crossorigin="anonymous"
    on:loadedmetadata={syncTextTracks}
    on:pause={reportCurrentProgress}
    on:ended={reportCurrentProgress}
  >
    {#each textSubtitleStreams as sub}
      <track
        id={`sub-${sub.stream_index}`}
        kind="subtitles"
        src={subtitleUrl(item.id, sub.stream_index, 'vtt')}
        srclang={sub.language || 'en'}
        label={`${sub.title || sub.language || 'Subtitle #' + sub.stream_index}${sub.is_forced ? ' (Forced)' : ''}`}
      />
    {/each}
  </video>

  <div class="row" style="margin-top: 0.75rem;">
    <label class="field">
      <span>Stream Mode</span>
      <select bind:value={playMode} on:change={() => startPlayback(videoEl?.currentTime ?? 0)}>
        <option value="auto">Auto</option>
        <option value="direct">Direct Play</option>
        <option value="remux">Remux (Stream Copy)</option>
        <option value="hls">HLS Transcode</option>
      </select>
    </label>

    <label class="field">
      <span>Max Bitrate</span>
      <select bind:value={maxBitrate} on:change={() => startPlayback(videoEl?.currentTime ?? 0)}>
        <option value={0}>Original / Unlimited</option>
        <option value={8000000}>8 Mbps (1080p)</option>
        <option value={4000000}>4 Mbps (720p)</option>
        <option value={1500000}>1.5 Mbps (480p)</option>
      </select>
    </label>

    {#if audioStreams.length > 0}
      <label class="field">
        <span>Audio Track</span>
        <select bind:value={selectedAudioIndex} on:change={() => startPlayback(videoEl?.currentTime ?? 0)}>
          <option value="">Default</option>
          {#each audioStreams as a}
            <option value={String(a.stream_index)}>
              #{a.stream_index} {a.language || 'und'} ({a.codec}, {a.channels || 2}ch) {a.title || ''}
            </option>
          {/each}
        </select>
      </label>
    {/if}

    {#if subtitleStreams.length > 0}
      <label class="field">
        <span>Subtitles</span>
        <select bind:value={selectedSubtitleIndex} on:change={handleSubtitleChange}>
          <option value="">Off</option>
          {#each subtitleStreams as s}
            <option value={String(s.stream_index)}>
              #{s.stream_index} {s.language || 'und'} {s.title || ''} ({s.codec})
              {isImageSubtitle(s) ? '[Burn-in HLS]' : ''}
            </option>
          {/each}
        </select>
      </label>
    {/if}
  </div>

  {#if item}
    <div class="row" style="margin-top: 0.75rem;">
      <button type="button" on:click={() => startPlayback(0)} disabled={loading}>Restart from Beginning</button>
      <button type="button" on:click={reportCurrentProgress}>Save Progress Now</button>
      <button type="button" on:click={togglePlayed}>
        {item.user_state?.played ? 'Mark Unplayed' : 'Mark Played'}
      </button>
      <button type="button" on:click={toggleFavorite}>
        {item.user_state?.is_favorite ? '★ Favorited' : '☆ Favorite'}
      </button>
      {#if playbackInfo?.session_id}
        <span class="muted">Session: <code>{playbackInfo.session_id}</code></span>
      {/if}
      {#if item.user_state?.position_ticks}
        <span class="muted">Saved Position: {formatDurationSeconds(ticksToSeconds(item.user_state.position_ticks))}</span>
      {/if}
    </div>
  {/if}
</section>
