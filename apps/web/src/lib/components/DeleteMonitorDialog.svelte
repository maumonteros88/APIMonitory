<script lang="ts">
	import { onMount } from 'svelte';
	import { matchesDeleteConfirmation } from '$lib/deleteConfirm';
	import Icon from './Icon.svelte';

	// Asks the user to type "Eliminar" before deleting one monitor. A native
	// modal <dialog>: the browser keeps focus inside it and closes it on
	// Escape (which only asks the page to close it, see handleCancel). name
	// is the monitor being deleted; onSubmit only fires once the confirmation
	// word matches.
	let {
		name,
		error,
		submitting,
		onCancel,
		onSubmit
	}: {
		name: string;
		error: string | null;
		submitting: boolean;
		onCancel: () => void;
		onSubmit: () => void;
	} = $props();

	const uid = $props.id();

	let confirmation = $state('');
	let dialog = $state<HTMLDialogElement>();
	let input = $state<HTMLInputElement>();

	const confirmed = $derived(matchesDeleteConfirmation(confirmation));

	onMount(() => {
		const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		dialog?.showModal();
		input?.focus();
		return () => {
			if (dialog?.open) dialog.close();
			// Safari leaves <body> as the active element because a click there
			// doesn't focus buttons: don't "restore" focus to it.
			if (opener?.isConnected && opener !== document.body) opener.focus();
		};
	});

	function handleCancel(event: Event) {
		event.preventDefault();
		if (!submitting) onCancel();
	}

	function handleSubmit(event: SubmitEvent) {
		event.preventDefault();
		if (confirmed && !submitting) onSubmit();
	}
</script>

<dialog bind:this={dialog} class="delete-dialog" aria-labelledby="{uid}-title" oncancel={handleCancel}>
	<form onsubmit={handleSubmit}>
		<div class="dialog-header">
			<h2 id="{uid}-title">Eliminar monitor</h2>
		</div>

		<p class="warning">
			Se eliminará <strong>{name}</strong> junto con todo su historial. Esta acción no se puede deshacer.
		</p>

		<div class="field">
			<label for="{uid}-confirm">Escribe Eliminar para confirmar</label>
			<input
				id="{uid}-confirm"
				type="text"
				autocomplete="off"
				autocapitalize="off"
				spellcheck="false"
				bind:value={confirmation}
				bind:this={input}
			/>
		</div>

		{#if error}
			<p class="form-error" role="alert">
				<Icon name="error-warning-line" size={16} />
				{error}
			</p>
		{/if}

		<div class="dialog-actions">
			<button type="button" class="ghost" disabled={submitting} onclick={onCancel}>Cancelar</button>
			<button type="submit" class="danger" disabled={!confirmed || submitting} aria-busy={submitting}>
				{#if submitting}
					<span class="spinner" aria-hidden="true"></span>
					Eliminando…
				{:else}
					Eliminar
				{/if}
			</button>
		</div>
	</form>
</dialog>

<style>
	.delete-dialog {
		width: 440px;
		max-width: calc(100vw - 32px);
		box-sizing: border-box;
		padding: 0;
		border: 1px solid var(--border-default);
		border-radius: 8px;
		background: var(--m-surface);
		color: var(--fg-1);
		box-shadow: 0 12px 28px -6px var(--m-shadow);
	}

	.delete-dialog::backdrop {
		background: var(--m-shadow);
	}

	form {
		padding: 24px;
		display: flex;
		flex-direction: column;
		gap: 16px;
	}

	.dialog-header h2 {
		margin: 0;
	}

	.warning {
		margin: 0;
		font-size: 14px;
		overflow-wrap: anywhere;
	}

	.field {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}

	label {
		font-size: 14px;
		font-weight: 600;
	}

	input {
		font: inherit;
		font-size: 16px;
		font-weight: 400;
		height: 44px;
		box-sizing: border-box;
		padding: 0 12px;
		border: 1px solid var(--border-default);
		border-radius: 4px;
		background: var(--bg-app);
		color: var(--fg-1);
		outline: none;
	}

	input:focus {
		border: 2px solid var(--primary-500);
		padding: 0 11px;
	}

	.form-error {
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: 14px;
		color: var(--m-bad-tx);
		margin: 0;
	}

	.dialog-actions {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: 8px;
		flex-wrap: wrap;
	}

	.dialog-actions button {
		height: 40px;
		padding: 0 16px;
		border: 0;
		border-radius: 4px;
		font-size: 14px;
		font-weight: 700;
		cursor: pointer;
	}

	.dialog-actions button:disabled {
		opacity: 0.6;
		cursor: not-allowed;
	}

	.ghost {
		background: none;
		color: var(--m-ink);
	}

	.danger {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		padding: 0 20px;
		background: var(--danger-500);
		color: #fff;
	}

	.danger:hover:not(:disabled) {
		background: color-mix(in srgb, var(--danger-500), #000 18%);
	}

	/* While deleting, the button shows progress rather than "not allowed". */
	.dialog-actions .danger[aria-busy='true']:disabled {
		cursor: progress;
	}

	.spinner {
		width: 14px;
		height: 14px;
		box-sizing: border-box;
		border: 2px solid currentColor;
		border-right-color: transparent;
		border-radius: 50%;
		animation: spin 0.7s linear infinite;
	}

	@keyframes spin {
		to {
			transform: rotate(360deg);
		}
	}

	/* No motion: the "Eliminando…" text alone says it is working. */
	@media (prefers-reduced-motion: reduce) {
		.spinner {
			display: none;
		}
	}
</style>
