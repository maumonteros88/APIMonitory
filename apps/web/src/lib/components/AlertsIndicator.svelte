<script lang="ts">
	import type { Monitor } from '$lib/api';
	import Icon from './Icon.svelte';

	// Whether a prod monitor's Slack alerts are on (yellow disc, bell) or off
	// (grey disc, crossed-out bell: red would read as an outage on a healthy
	// monitor). Alerts only fire in prod, so other
	// environments show nothing. The color lives in a filled disc, not in a
	// thin colored stroke: a stroke can't be read on white (light theme) or on
	// a yellow or red board tile. The white ring keeps the disc visible on
	// those tiles. 'board' adds its own spacing because it sits inline before
	// a label; in the list the row's flex gap already spaces it.
	let {
		monitor,
		variant = 'list'
	}: { monitor: Pick<Monitor, 'environment' | 'alertsEnabled'>; variant?: 'list' | 'board' } = $props();

	const label = $derived(monitor.alertsEnabled ? 'Avisos de Slack activados' : 'Avisos de Slack desactivados');
</script>

{#if monitor.environment === 'prod'}
	<span
		class="alerts {variant}"
		class:on={monitor.alertsEnabled}
		class:off={!monitor.alertsEnabled}
		role="img"
		aria-label={label}
		title={label}
	>
		<Icon name={monitor.alertsEnabled ? 'notification-fill' : 'notification-off-fill'} size={12} />
	</span>
{/if}

<style>
	.alerts {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		flex-shrink: 0;
		vertical-align: middle;
		width: 20px;
		height: 20px;
		border-radius: 999px;
		box-shadow: 0 0 0 2px #fff;
	}

	.on {
		background: var(--warning-500);
		color: #1a1a1a;
	}

	.off {
		background: var(--neutral-600);
		color: #fff;
	}

	.board {
		margin-inline: 2px 8px;
	}
</style>
