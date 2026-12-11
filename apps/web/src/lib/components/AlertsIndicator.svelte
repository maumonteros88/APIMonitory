<script lang="ts">
	import type { Monitor } from '$lib/api';
	import { alertsLabel, isInQuietHours } from '$lib/quietHours';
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
	}: { monitor: Pick<Monitor, 'environment' | 'alertsEnabled' | 'alertsQuiet'>; variant?: 'list' | 'board' } =
		$props();

	// With a quiet window the disc stays yellow (alerts are on) and the label
	// names the window. A moon replaces the bell while the browser's clock is
	// inside it: the server uses its own timezone, so this is only a hint.
	const QUIET_CLOCK_MS = 30_000;
	let now = $state(new Date());
	const quiet = $derived(monitor.alertsEnabled ? monitor.alertsQuiet : null);
	$effect(() => {
		if (!quiet) return;
		now = new Date();
		const handle = setInterval(() => (now = new Date()), QUIET_CLOCK_MS);
		return () => clearInterval(handle);
	});
	const inQuiet = $derived(quiet !== null && isInQuietHours(quiet, now));
	const label = $derived(alertsLabel(monitor.alertsEnabled, quiet, inQuiet));
	const icon = $derived(!monitor.alertsEnabled ? 'notification-off-fill' : inQuiet ? 'moon-line' : 'notification-fill');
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
		<Icon name={icon} size={12} />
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
