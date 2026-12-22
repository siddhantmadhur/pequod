<script>
  import { onMount } from 'svelte';
  import { authBootstrapped, bootstrapApp, currentUser, serverInfo } from './lib/store.js';
  import { matchRoute, navigate, route } from './lib/router.js';
  import Nav from './components/Nav.svelte';
  import WizardPage from './pages/WizardPage.svelte';
  import LoginPage from './pages/LoginPage.svelte';
  import RegisterPage from './pages/RegisterPage.svelte';
  import OAuthCallbackPage from './pages/OAuthCallbackPage.svelte';
  import PendingApprovalPage from './pages/PendingApprovalPage.svelte';
  import AccountPage from './pages/AccountPage.svelte';
  import AdminPage from './pages/AdminPage.svelte';
  import BrowsePage from './pages/BrowsePage.svelte';
  import ItemDetailPage from './pages/ItemDetailPage.svelte';
  import PlayerPage from './pages/PlayerPage.svelte';

  onMount(() => {
    bootstrapApp();
  });

  $: matched = matchRoute($route.path);

  $: if ($authBootstrapped) {
    const publicRoutes = new Set(['wizard', 'login', 'register', 'oauth-callback', 'pending-approval']);

    if ($serverInfo && !$serverInfo.finished_wizard && matched.name !== 'wizard') {
      navigate('/wizard');
    } else if ($serverInfo?.finished_wizard && matched.name === 'wizard') {
      navigate($currentUser ? '/browse' : '/login');
    } else if (matched.name === 'root' || matched.name === 'unknown') {
      if (!$currentUser) {
        navigate('/login');
      } else if (!$currentUser.is_approved) {
        navigate('/pending-approval');
      } else {
        navigate('/browse');
      }
    } else if (!$currentUser && !publicRoutes.has(matched.name)) {
      navigate('/login');
    } else if (
      $currentUser &&
      !$currentUser.is_approved &&
      !['pending-approval', 'oauth-callback', 'login'].includes(matched.name)
    ) {
      navigate('/pending-approval');
    }
  }
</script>

<Nav />

<main>
  {#if !$authBootstrapped}
    <p class="muted">Loading Pequod Media Server...</p>
  {:else if matched.name === 'wizard'}
    <WizardPage />
  {:else if matched.name === 'login'}
    <LoginPage />
  {:else if matched.name === 'register'}
    <RegisterPage />
  {:else if matched.name === 'oauth-callback'}
    <OAuthCallbackPage />
  {:else if matched.name === 'pending-approval'}
    <PendingApprovalPage />
  {:else if matched.name === 'account'}
    <AccountPage />
  {:else if matched.name === 'admin'}
    {#if $currentUser?.role === 0}
      <AdminPage />
    {:else}
      <div class="notice error">Administrator privileges are required to view this page.</div>
    {/if}
  {:else if matched.name === 'browse'}
    <BrowsePage />
  {:else if matched.name === 'item'}
    <ItemDetailPage />
  {:else if matched.name === 'play'}
    <PlayerPage />
  {/if}
</main>
