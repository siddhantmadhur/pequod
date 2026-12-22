<script>
  import { onMount } from 'svelte';
  import { api } from '../lib/api.js';
  import { loadCurrentUser, serverInfo } from '../lib/store.js';
  import { navigate, route } from '../lib/router.js';
  import { formatDate } from '../lib/format.js';

  let token = '';
  let invite = null;
  let inviteErr = '';
  let providers = [];

  let username = '';
  let displayName = '';
  let email = '';
  let password = '';
  let busy = false;
  let errMsg = '';

  async function loadInviteDetails(tok) {
    invite = null;
    inviteErr = '';
    if (!tok) return;
    try {
      invite = await api.getInvite(tok);
      if (invite?.email && !email) {
        email = invite.email;
      }
    } catch (err) {
      inviteErr = err.message || 'Invalid or expired invite token.';
    }
  }

  onMount(async () => {
    token = $route.params.get('token') || '';
    if (token) {
      await loadInviteDetails(token);
    }
    try {
      providers = await api.getOAuthProviders();
    } catch {
      providers = $serverInfo?.oauth_providers || [];
    }
  });

  async function handleRegister(e) {
    e.preventDefault();
    errMsg = '';
    busy = true;
    try {
      await api.registerWithInvite({
        token: token.trim(),
        username: username.trim(),
        password,
        display_name: displayName.trim() || undefined,
        email: email.trim() || undefined
      });
      const user = await loadCurrentUser();
      if (user && !user.is_approved) {
        navigate('/pending-approval');
      } else {
        navigate('/browse');
      }
    } catch (err) {
      errMsg = err.message || 'Registration failed.';
    } finally {
      busy = false;
    }
  }

  function registerWithOAuth(providerName) {
    window.location.href = api.oauthStartUrl(providerName, token.trim());
  }
</script>

<h1>Create Account via Invite</h1>

<section class="panel">
  <div class="row">
    <label class="field" style="flex: 1; min-width: 240px;">
      <span>Invite Token</span>
      <input type="text" bind:value={token} placeholder="Paste invite token" />
    </label>
    <button type="button" style="align-self: flex-end;" on:click={() => loadInviteDetails(token.trim())}>
      Verify Token
    </button>
  </div>

  {#if inviteErr}
    <div class="notice error">{inviteErr}</div>
  {:else if invite}
    <div class="notice ok">
      Valid invite — Role: <strong>{invite.role === 0 ? 'Admin' : 'User'}</strong>
      {#if invite.email}| Email: <code>{invite.email}</code>{/if}
      | Uses: {invite.use_count}/{invite.max_uses}
      {#if invite.expires_at}| Expires: {formatDate(invite.expires_at)}{/if}
    </div>
  {/if}
</section>

{#if errMsg}
  <div class="notice error">{errMsg}</div>
{/if}

<section class="panel">
  <form class="stack" on:submit={handleRegister}>
    <label class="field">
      <span>Username</span>
      <input type="text" bind:value={username} required autocomplete="username" />
    </label>
    <label class="field">
      <span>Display Name (optional)</span>
      <input type="text" bind:value={displayName} />
    </label>
    <label class="field">
      <span>Email (optional)</span>
      <input type="email" bind:value={email} autocomplete="email" />
    </label>
    <label class="field">
      <span>Password</span>
      <input type="password" bind:value={password} required autocomplete="new-password" />
    </label>
    <div class="row">
      <button type="submit" class="primary" disabled={busy || !token.trim()}>
        {busy ? 'Creating account...' : 'Register'}
      </button>
      <a href="#/login">Back to Login</a>
    </div>
  </form>
</section>

{#if providers.length > 0 && token.trim()}
  <section class="panel">
    <h3>Or Register With OAuth</h3>
    <div class="row">
      {#each providers as p}
        <button type="button" on:click={() => registerWithOAuth(p.name)}>
          Register with {p.display_name || p.name}
        </button>
      {/each}
    </div>
  </section>
{/if}
