<script lang="ts">
	import type { DayHistory } from '$lib/api';
	import { dayColor } from '$lib/format';
	import DayTooltip from './DayTooltip.svelte';

	let {
		history,
		monitorId,
		height = 34
	}: { history: DayHistory[]; monitorId: string; height?: number } = $props();

	let hoveredDate = $state<string | null>(null);
	let tooltipPos = $state({ x: 0, y: 0 });

	const hoveredDay = $derived(history.find((d) => d.date === hoveredDate) ?? null);

	function showTooltip(day: DayHistory, event: MouseEvent) {
		hoveredDate = day.date;
		tooltipPos = { x: event.clientX, y: event.clientY };
	}

	function moveTooltip(event: MouseEvent) {
		tooltipPos = { x: event.clientX, y: event.clientY };
	}

	function hideTooltip() {
		hoveredDate = null;
	}
</script>

<div class="bars" style="height: {height}px" onmouseleave={hideTooltip} role="img" aria-label="Disponibilidad diaria de los últimos {history.length} días">
	{#each history as day (day.date)}
		<div
			class="bar"
			class:hovered={hoveredDate === day.date}
			role="presentation"
			style="background: {dayColor(day.state)}"
			onmouseenter={(event) => showTooltip(day, event)}
			onmousemove={moveTooltip}
		></div>
	{/each}
</div>

{#if hoveredDay}
	<DayTooltip day={hoveredDay} x={tooltipPos.x} y={tooltipPos.y} {monitorId} />
{/if}

<style>
	.bars {
		display: flex;
		gap: 2px;
	}

	.bar {
		flex: 1;
		border-radius: 2px;
		cursor: pointer;
	}

	/* The hovered day keeps its color; a ring marks it instead. */
	.bar.hovered {
		outline: 2px solid var(--fg-1);
		outline-offset: 1px;
	}
</style>
