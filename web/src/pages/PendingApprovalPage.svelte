<script>
  import { api } from '../lib/api.js';
  import { currentUser, loadCurrentUser, signOut } from '../lib/store.js';
  import { navigate } from '../lib/router.js';

  let checking = false;
  let infoMsg = '';

  async function refreshStatus() {
    checking = true;
    infoMsg = '';
    try {
      const user = await loadCurrentUser();
      if (user?.is_approved) {
        navigate('/browse');
      } else {
        infoMsg = 'Your account is still awaiting administrator approval.';
      }
    } finally {
      checking = false;
    }
  }
</script>

<h1>Pending Administrator Approval</h1>

<section class="panel">
  <p>
    Your account
    {#if $currentUser}
      (<strong>{$currentUser.username}</strong>)
    {/if}
    has been created and is waiting for an administrator to approve access.
  </p>
  <p class="muted">
    You will not be able to browse libraries, stream media, or authenticate Jellyfin clients until approved.
  </p>

  {#if infoMsg}
    <div class="notice warn">{infoMsg}</div>
  {/if}

  <div class="row">
    {#if $currentUser}
      <button type="button" class="primary" on:click={refreshStatus} disabled={checking}>
        {checking ? 'Checking...' : 'Check Approval Status'}
      </button>
      <button type="button" on:click={signOut}>Sign Out</button>
    {:else}
      <a class="btn primary" href="#/login">Back to Login</a>
    {/if}
  </div>
</section>
