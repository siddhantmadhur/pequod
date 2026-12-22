<script>
  import { onMount } from 'svelte';
  import { api } from '../lib/api.js';
  import { loadCurrentUser, serverInfo } from '../lib/store.js';
  import { navigate, route } from '../lib/router.js';

  let username = '';
  let password = '';
  let providers = [];
  let busy = false;
  let errMsg = '';
  let inviteInput = '';

  $: queryError = $route.params.get('error');

  onMount(async () => {
    try {
      providers = await api.getOAuthProviders();
    } catch {
      providers = $serverInfo?.oauth_providers || [];
    }
  });

  async function handleLogin(e) {
    e.preventDefault();
    errMsg = '';
    busy = true;
    try {
      await api.login(username.trim(), password);
      const user = await loadCurrentUser();
      if (user && !user.is_approved) {
        navigate('/pending-approval');
      } else {
        navigate('/browse');
      }
    } catch (err) {
      if (err.status === 403 && (err.message || '').toLowerCase().includes('approval')) {
        navigate('/pending-approval');
        return;
      }
      errMsg = err.message || 'Login failed.';
    } finally {
      busy = false;
    }
  }

  function startOAuth(providerName) {
    window.location.href = api.oauthStartUrl(providerName);
  }

  function goInvite(e) {
    e.preventDefault();
    if (!inviteInput.trim()) return;
    navigate(`/register?token=${encodeURIComponent(inviteInput.trim())}`);
  }
</script>

<h1>Sign In to {$serverInfo?.server_name || 'Pequod'}</h1>

{#if queryError}
  <div class="notice error">{queryError}</div>
{/if}
{#if errMsg}
  <div class="notice error">{errMsg}</div>
{/if}

<section class="panel">
  <form class="stack" on:submit={handleLogin}>
    <label class="field">
      <span>Username or Email</span>
      <input type="text" bind:value={username} required autocomplete="username" />
    </label>
    <label class="field">
      <span>Password</span>
      <input type="password" bind:value={password} required autocomplete="current-password" />
    </label>
    <div class="row">
      <button type="submit" class="primary" disabled={busy}>
        {busy ? 'Signing in...' : 'Sign In'}
      </button>
    </div>
  </form>
</section>

{#if providers.length > 0}
  <section class="panel">
    <h3>Or Sign In With</h3>
    <div class="row">
      {#each providers as p}
        <button type="button" on:click={() => startOAuth(p.name)}>
          Continue with {p.display_name || p.name}
        </button>
      {/each}
    </div>
  </section>
{/if}

<details>
  <summary>Have an Invite Token?</summary>
  <form class="row" style="margin-top: 0.65rem;" on:submit={goInvite}>
    <input type="text" bind:value={inviteInput} placeholder="Paste invite token..." style="min-width: 260px;" />
    <button type="submit">Redeem Invite</button>
  </form>
</details>
