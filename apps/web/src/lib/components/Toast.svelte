<script lang="ts" module>
	export interface ToastContent {
		tone: 'ok' | 'warn' | 'bad';
		title: string;
		detail: string;
	}
</script>

<script lang="ts">
	import Icon from './Icon.svelte';

	let { toast, onClose }: { toast: ToastContent | null; onClose: () => void } = $props();
</script>

<!-- The live region stays in the DOM so that screen readers announce the
     content that appears inside it. -->
<div class="toast-region" role="status" aria-live="polite">
	{#if toast}
		{#key toast}
			<div class="toast {toast.tone}">
				<span class="toast-icon">
					<Icon name={toast.tone === 'ok' ? 'checkbox-circle-fill' : 'error-warning-fill'} />
				</span>
				<div class="toast-copy">
					<span class="toast-title">{toast.title}</span>
					<span class="toast-detail">{toast.detail}</span>
				</div>
				<button type="button" class="toast-close" aria-label="Cerrar aviso" onclick={onClose}>
					<Icon name="close-line" size={18} />
				</button>
			</div>
		{/key}
	{/if}
</div>

<style>
	.toast-region {
		position: fixed;
		right: 16px;
		bottom: 16px;
		z-index: 60;
		width: 360px;
		max-width: calc(100vw - 32px);
		pointer-events: none;
	}

	.toast {
		--accent: var(--m-ok-tx);
		pointer-events: auto;
		box-sizing: border-box;
		display: flex;
		align-items: flex-start;
		gap: 12px;
		padding: 12px 8px 12px 16px;
		border: 1px solid var(--border-default);
		border-left: 4px solid var(--accent);
		border-radius: 8px;
		background: var(--m-surface);
		color: var(--fg-1);
		box-shadow: 0 12px 28px -6px var(--m-shadow);
		animation: toast-in 0.2s ease-out;
	}

	.toast.warn {
		--accent: var(--m-warn-ink);
	}

	.toast.bad {
		--accent: var(--m-bad-ink);
	}

	.toast-icon {
		display: flex;
		margin-top: 1px;
		color: var(--accent);
		flex-shrink: 0;
	}

	.toast-copy {
		display: flex;
		flex-direction: column;
		gap: 2px;
		min-width: 0;
		flex: 1;
	}

	.toast-title {
		font-size: 14px;
		font-weight: 700;
	}

	.toast-detail {
		font-size: 13px;
		color: var(--m-sub-tx);
		overflow-wrap: anywhere;
	}

	.toast-close {
		display: flex;
		align-items: center;
		justify-content: center;
		width: 28px;
		height: 28px;
		padding: 0;
		border: 0;
		border-radius: 4px;
		background: transparent;
		color: var(--m-sub-tx);
		cursor: pointer;
		flex-shrink: 0;
	}

	.toast-close:hover {
		background: var(--m-soft);
		color: var(--m-ink);
	}

	@keyframes toast-in {
		from {
			opacity: 0;
			transform: translateY(8px);
		}
		to {
			opacity: 1;
			transform: translateY(0);
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.toast {
			animation: none;
		}
	}
</style>
