<script module lang="ts">
	import { defineVeilLoader } from '$lib/veil/veilLoader';

	// Registered before any instance renders, so the element is already
	// upgraded when Svelte sets its attributes. A no-op during prerender.
	defineVeilLoader();

	const FALLBACK_COLORS = '#1a1d21,#aeb8c4';

	// Bumped when <html>'s data-theme changes so every instance re-resolves
	// its colors. One observer for all of them, started by the first mount.
	let themeVersion = $state(0);
	let observing = false;

	function observeTheme() {
		if (observing) return;
		observing = true;
		new MutationObserver(() => themeVersion++).observe(document.documentElement, {
			attributes: true,
			attributeFilter: ['data-theme']
		});
	}

	// <veil-loader> only parses hex, so the theme tokens are resolved here.
	function resolveColors(): string {
		if (typeof document === 'undefined') return FALLBACK_COLORS;
		const style = getComputedStyle(document.documentElement);
		const base = style.getPropertyValue('--veil-base').trim();
		const light = style.getPropertyValue('--veil-light').trim();
		return base && light ? `${base},${light}` : FALLBACK_COLORS;
	}
</script>

<script lang="ts">
	import { onMount } from 'svelte';

	// A decorative block that fills its container (which needs a definite
	// height): dot is the halftone pitch in px, radius and feather shape the
	// soft-edged mask. Never wrap real content in it: its blur reveal would
	// put a filter on an ancestor of position: fixed elements.
	let {
		dot,
		radius,
		feather,
		speed
	}: {
		dot: number;
		radius: number;
		feather: number;
		speed?: number;
	} = $props();

	onMount(observeTheme);

	const colors = $derived.by(() => {
		void themeVersion;
		return resolveColors();
	});
</script>

<veil-loader
	aria-hidden="true"
	{colors}
	{dot}
	{speed}
	style:--veil-radius="{radius}px"
	style:--veil-feather="{feather}px"
></veil-loader>

<style>
	/* aspect-ratio: auto, or the element's own 1:1 would apply whenever the
	   container's height is not definite. */
	veil-loader {
		display: block;
		width: 100%;
		height: 100%;
		aspect-ratio: auto;
	}
</style>
