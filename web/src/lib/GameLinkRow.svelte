<!-- web/src/lib/GameLinkRow.svelte -->
<script lang="ts">
  import { appState, chooseGameLink } from '../state.svelte'

  let selected = $state(appState.me?.gameLink ?? '')

  $effect(() => {
    selected = appState.me?.gameLink ?? ''
  })

  async function handleChange(e: Event) {
    const previous = appState.me?.gameLink ?? ''
    const next = (e.target as HTMLSelectElement).value
    selected = next // optimistic
    if (!(await chooseGameLink(next))) selected = previous
  }
</script>

{#if appState.me}
  <label class="toggle-row">
    <span class="toggle-label">
      <span class="toggle-label-title">Link to</span>
    </span>
    <select value={selected} onchange={handleChange}>
      {#each appState.me.gameLinks as link (link.id)}
        <option value={link.id}>{link.label}</option>
      {/each}
    </select>
  </label>
{/if}
