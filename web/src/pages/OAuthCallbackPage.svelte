<script>
  import { onMount } from 'svelte';
  import { setTokens } from '../lib/api.js';
  import { loadCurrentUser } from '../lib/store.js';
  import { navigate, route } from '../lib/router.js';

  let statusMsg = 'Completing sign-in...';
  let errMsg = '';

  onMount(async () => {
    const params = $route.params;
    const error = params.get('error');
    if (error) {
      errMsg = error;
      return;
    }

    const access = params.get('access_token');
    const refresh = params.get('refresh_token');
    const pending = params.get('pending_approval') === 'true' || params.get('pending_approval') === '1';
    const linked = params.get('linked') === 'true' || params.get('linked') === '1';

    if (access) {
      setTokens(access, refresh || '');
    }

    if (pending) {
      navigate('/pending-approval');
      return;
    }

    const user = await loadCurrentUser();
    if (linked) {
      navigate('/account');
      return;
    }
    if (!user) {
      errMsg = 'No session tokens received from OAuth callback.';
      return;
    }
    if (!user.is_approved) {
      navigate('/pending-approval');
      return;
    }
    navigate('/browse');
  });
</script>

<h1>OAuth Sign-In</h1>
{#if errMsg}
  <div class="notice error">{errMsg}</div>
  <p><a href="#/login">Return to Login</a></p>
{:else}
  <p class="muted">{statusMsg}</p>
{/if}
