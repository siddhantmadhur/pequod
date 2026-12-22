<script>
  import { serverInfo, currentUser, signOut } from '../lib/store.js';
  import { route } from '../lib/router.js';
</script>

<header class="topbar">
  <nav>
    <div class="nav-links">
      <a class="brand" href="#/browse">
        {$serverInfo?.server_name || 'Pequod'}
      </a>
      {#if $serverInfo && !$serverInfo.finished_wizard}
        <a href="#/wizard" class:active={$route.path === '/wizard'}>Setup Wizard</a>
      {:else if $currentUser && $currentUser.is_approved}
        <a href="#/browse" class:active={$route.path === '/browse'}>Browse</a>
        <a href="#/account" class:active={$route.path === '/account'}>My Account</a>
        {#if $currentUser.role === 0}
          <a href="#/admin" class:active={$route.path === '/admin'}>Admin</a>
        {/if}
      {:else if $currentUser && !$currentUser.is_approved}
        <a href="#/pending-approval">Approval Status</a>
      {:else}
        <a href="#/login">Login</a>
      {/if}
    </div>

    <div class="nav-user">
      {#if $currentUser}
        <span class="muted">
          {$currentUser.display_name || $currentUser.username}
          {#if $currentUser.role === 0}
            <span class="badge">Admin</span>
          {/if}
        </span>
        <button type="button" on:click={signOut}>Sign Out</button>
      {:else if $serverInfo?.finished_wizard}
        <a class="btn" href="#/login">Sign In</a>
      {/if}
    </div>
  </nav>
</header>
