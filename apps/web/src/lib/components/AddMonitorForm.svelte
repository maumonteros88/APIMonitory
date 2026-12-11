<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import type { AlertsQuiet, Environment, Monitor, MonitorKind, NewMonitorInput } from '$lib/api';
	import { prefillCompany } from '$lib/companies';
	import { parseExpectedStatus } from '$lib/expectedStatus';
import { parseQuietHours } from '$lib/quietHours';
	import Icon from './Icon.svelte';

	// When set, the form edits this monitor instead of creating a new one.
	// Its URL is shown but locked: changing the probe target is a bigger
	// change than a rename and isn't part of this form. services feeds the
	// Servicio suggestions, companies the Empresa ones, and companyByService
	// says which company each existing service has (Empresa follows the
	// Servicio value, see prefillCompany). On create, defaultService / defaultKind /
	// defaultEnvironment prefill the fields from wherever the form was opened
	// (they stay editable) and prefillNote says where they came from.
	let {
		editingMonitor = null,
		services,
		companies,
		companyByService,
		defaultService = null,
		defaultKind = null,
		defaultEnvironment,
		prefillNote = null,
		error,
		submitting,
		onCancel,
		onSubmit
	}: {
		editingMonitor?: Monitor | null;
		services: string[];
		companies: string[];
		companyByService: ReadonlyMap<string, string>;
		defaultService?: string | null;
		defaultKind?: MonitorKind | null;
		defaultEnvironment: Environment | null;
		prefillNote?: string | null;
		error: string | null;
		submitting: boolean;
		onCancel: () => void;
		onSubmit: (input: NewMonitorInput) => void;
	} = $props();

	const KIND_OPTIONS: { value: MonitorKind; label: string }[] = [
		{ value: 'front', label: 'Front' },
		{ value: 'api', label: 'API' }
	];

	const ENV_OPTIONS: { value: Environment | null; label: string }[] = [
		{ value: null, label: 'Sin asignar' },
		{ value: 'dev', label: 'Dev' },
		{ value: 'qa', label: 'QA' },
		{ value: 'prepro', label: 'Prepro' },
		{ value: 'prod', label: 'Prod' }
	];

	const uid = $props.id();

	// The page re-creates this form (keyed on the monitor id, or on the
	// prefill when creating) each time it opens, so the fields only take the
	// props' initial values.
	const initial = untrack(() => ({
		monitor: editingMonitor,
		service: defaultService,
		kind: defaultKind,
		environment: defaultEnvironment,
		company: (defaultService && companyByService.get(defaultService)) || ''
	}));

	let name = $state(initial.monitor?.name ?? '');
	let url = $state(initial.monitor?.url ?? '');
	let description = $state(initial.monitor?.description ?? '');
	let service = $state(initial.monitor?.service ?? initial.service ?? '');
	// A monitor's own company is the user's; the one that comes with the
	// service a "+" button was clicked on is the form's, so it follows the
	// Servicio field until the user touches Empresa.
	let companyField = $state(
		initial.monitor
			? { value: initial.monitor.company ?? '', auto: false }
			: { value: initial.company, auto: initial.company !== '' }
	);
	let kind = $state<MonitorKind>(initial.monitor?.kind ?? initial.kind ?? 'api');
	let environment = $state<Environment | null>(
		initial.monitor ? initial.monitor.environment : initial.environment
	);

	// Kept while the checkbox is hidden (any environment but prod), so
	// editing a monitor never changes a flag the user can't see.
	let alertsEnabled = $state(initial.monitor?.alertsEnabled ?? true);

	// Kept as text so an empty field means "no expected status" (any 2xx).
	let expectedStatus = $state(initial.monitor?.expectedStatus?.toString() ?? '');
	let expectedStatusError = $state<string | null>(null);

	// The quiet window is two time inputs ("HH:MM", or empty). It is only
	// editable while Slack alerts are on; otherwise the stored window is sent
	// back unchanged, like the alerts flag above.
	let quietFrom = $state(initial.monitor?.alertsQuiet?.from ?? '');
	let quietTo = $state(initial.monitor?.alertsQuiet?.to ?? '');
	let quietError = $state<string | null>(null);
	const quietVisible = $derived(environment === 'prod' && alertsEnabled);

	let nameInput = $state<HTMLInputElement>();
	let quietFromInput = $state<HTMLInputElement>();
	let expectedStatusInput = $state<HTMLInputElement>();

	const title = $derived.by(() => {
		if (editingMonitor) return 'Editar monitor';
		return initial.service ? `Nuevo monitor en ${initial.service}` : 'Nuevo monitor';
	});

	const namePlaceholder = $derived(
		initial.service ? `${initial.service} ${kind === 'front' ? 'web' : 'API'}` : 'API de pagos'
	);
	const urlPlaceholder = $derived(kind === 'front' ? 'https://app.ejemplo.com' : 'https://api.ejemplo.com/health');

	// Opened from a service's "+" button, often far down the page: moving
	// focus to the first empty field also scrolls the form into view.
	onMount(() => {
		if (!initial.monitor && initial.service) nameInput?.focus();
	});

	const urlHelp = $derived(
		kind === 'front'
			? 'Para un front alcanza con la URL del sitio: se considera operativo si responde 2xx.'
			: 'El endpoint de health de la API. Si devuelve un JSON con "commit", se muestra en la tarjeta.'
	);

	function handleServiceInput(event: Event & { currentTarget: HTMLInputElement }) {
		companyField = prefillCompany(companyField, companyByService.get(event.currentTarget.value.trim()) ?? null);
	}

	function handleSubmit(event: SubmitEvent) {
		event.preventDefault();
		const parsed = parseExpectedStatus(expectedStatus);
		if (!parsed.ok) {
			expectedStatusError = parsed.error;
			expectedStatusInput?.focus();
			return;
		}
		let alertsQuiet: AlertsQuiet | null = initial.monitor?.alertsQuiet ?? null;
		if (quietVisible) {
			const quiet = parseQuietHours(quietFrom, quietTo);
			if (!quiet.ok) {
				quietError = quiet.error;
				quietFromInput?.focus();
				return;
			}
			alertsQuiet = quiet.value;
		}
		onSubmit({
			name: name.trim(),
			url: url.trim(),
			description: description.trim(),
			service: service.trim() || null,
			company: companyField.value.trim() || null,
			kind,
			environment,
			alertsEnabled,
			// null (not left out) so editing a monitor can clear it.
			expectedStatus: parsed.value,
			// null (not left out) so editing a monitor can clear it.
			alertsQuiet
		});
	}
</script>

<form class="add-form" onsubmit={handleSubmit}>
	<div class="form-header">
		<h2>{title}</h2>
		<button type="button" class="icon-button" onclick={onCancel} aria-label="Cerrar formulario">
			<Icon name="close-line" />
		</button>
	</div>
	{#if prefillNote && !editingMonitor}
		<p class="prefill-note">{prefillNote}</p>
	{/if}

	<div class="form-grid">
		<div class="field">
			<label for="{uid}-name">Nombre</label>
			<input
				id="{uid}-name"
				type="text"
				placeholder={namePlaceholder}
				bind:value={name}
				bind:this={nameInput}
				required
			/>
		</div>

		<div class="field">
			<label for="{uid}-url">URL a verificar</label>
			<input
				id="{uid}-url"
				type="text"
				placeholder={urlPlaceholder}
				aria-describedby="{uid}-url-help"
				bind:value={url}
				required
				disabled={!!editingMonitor}
			/>
			<span id="{uid}-url-help" class="help">{urlHelp}</span>
		</div>

		<div class="field">
			<span id="{uid}-kind" class="field-label">Tipo</span>
			<div class="segmented" role="group" aria-labelledby="{uid}-kind">
				{#each KIND_OPTIONS as option (option.label)}
					<button
						type="button"
						class="segmented-option"
						class:active={kind === option.value}
						aria-pressed={kind === option.value}
						onclick={() => (kind = option.value)}
					>
						{option.label}
					</button>
				{/each}
			</div>
		</div>

		<div class="field">
			<span id="{uid}-env" class="field-label">Ambiente</span>
			<div class="segmented" role="group" aria-labelledby="{uid}-env">
				{#each ENV_OPTIONS as option (option.label)}
					<button
						type="button"
						class="segmented-option"
						class:active={environment === option.value}
						aria-pressed={environment === option.value}
						onclick={() => (environment = option.value)}
					>
						{option.label}
					</button>
				{/each}
			</div>
		</div>
	</div>

	<div class="field">
		<label for="{uid}-expected-status">Código HTTP esperado <span class="optional">(opcional)</span></label>
		<input
			id="{uid}-expected-status"
			type="text"
			inputmode="numeric"
			placeholder="401"
			maxlength="3"
			autocomplete="off"
			aria-describedby="{uid}-expected-status-help{expectedStatusError ? ` ${uid}-expected-status-error` : ''}"
			aria-invalid={expectedStatusError ? true : undefined}
			bind:value={expectedStatus}
			bind:this={expectedStatusInput}
			oninput={() => (expectedStatusError = null)}
		/>
		<span id="{uid}-expected-status-help" class="help">
			Déjalo vacío para aceptar cualquier respuesta 2xx. Úsalo solo si el servicio no tiene health: por ejemplo 401 si responde así cuando está levantado.
		</span>
		{#if expectedStatusError}
			<span id="{uid}-expected-status-error" class="field-error" role="alert">{expectedStatusError}</span>
		{/if}
	</div>

	{#if environment === 'prod'}
		<div class="field-check">
			<input id="{uid}-alerts" type="checkbox" bind:checked={alertsEnabled} />
			<label for="{uid}-alerts">Avisar a Slack si se cae o se recupera</label>
		</div>
		{#if alertsEnabled}
			<fieldset class="quiet">
				<legend>Sin avisos entre <span class="optional">(opcional)</span></legend>
				<div class="quiet-row">
					<label class="visually-hidden" for="{uid}-quiet-from">Inicio de la franja sin avisos</label>
					<input
						id="{uid}-quiet-from"
						type="time"
						aria-describedby="{uid}-quiet-help{quietError ? ` ${uid}-quiet-error` : ''}"
						aria-invalid={quietError ? true : undefined}
						bind:value={quietFrom}
						bind:this={quietFromInput}
						oninput={() => (quietError = null)}
					/>
					<span aria-hidden="true">y</span>
					<label class="visually-hidden" for="{uid}-quiet-to">Fin de la franja sin avisos</label>
					<input
						id="{uid}-quiet-to"
						type="time"
						aria-describedby="{uid}-quiet-help{quietError ? ` ${uid}-quiet-error` : ''}"
						aria-invalid={quietError ? true : undefined}
						bind:value={quietTo}
						oninput={() => (quietError = null)}
					/>
					{#if quietFrom !== '' || quietTo !== ''}
						<button
							type="button"
							class="link-button"
							onclick={() => {
								quietFrom = '';
								quietTo = '';
								quietError = null;
							}}
						>
							Quitar franja
						</button>
					{/if}
				</div>
				<span id="{uid}-quiet-help" class="help">
					Todos los días, hora de Argentina. Si sigue caído al terminar la franja, avisa.
				</span>
				{#if quietError}
					<span id="{uid}-quiet-error" class="field-error" role="alert">{quietError}</span>
				{/if}
			</fieldset>
		{/if}
	{/if}

	<div class="field">
		<label for="{uid}-service">Servicio <span class="optional">(opcional)</span></label>
		<input
			id="{uid}-service"
			type="text"
			placeholder="Pagos"
			list="{uid}-services"
			maxlength="80"
			autocomplete="off"
			aria-describedby="{uid}-service-help"
			bind:value={service}
			oninput={handleServiceInput}
		/>
		<datalist id="{uid}-services">
			{#each services as option (option)}
				<option value={option}></option>
			{/each}
		</datalist>
		<span id="{uid}-service-help" class="help">
			Agrupa el front y la API de un mismo servicio. Elige uno existente o escribe uno nuevo.
		</span>
	</div>

	<div class="field">
		<label for="{uid}-company">Empresa <span class="optional">(opcional)</span></label>
		<input
			id="{uid}-company"
			type="text"
			placeholder="Empresa A"
			list="{uid}-companies"
			maxlength="80"
			autocomplete="off"
			aria-describedby="{uid}-company-help"
			bind:value={companyField.value}
			oninput={() => (companyField.auto = false)}
		/>
		<datalist id="{uid}-companies">
			{#each companies as option (option)}
				<option value={option}></option>
			{/each}
		</datalist>
		<span id="{uid}-company-help" class="help">
			Agrupa los servicios de una misma empresa. Elige una existente o escribe una nueva.
		</span>
	</div>

	<div class="field">
		<label for="{uid}-description">Descripción <span class="optional">(opcional)</span></label>
		<textarea
			id="{uid}-description"
			rows="2"
			placeholder="Qué hace y quién lo usa"
			bind:value={description}
		></textarea>
	</div>

	{#if error}
		<p class="form-error">
			<Icon name="error-warning-line" size={16} />
			{error}
		</p>
	{/if}

	<div class="form-actions">
		<button type="button" class="ghost" disabled={submitting} onclick={onCancel}>Cancelar</button>
		<button type="submit" class="primary" disabled={submitting} aria-busy={submitting}>
			{#if submitting}
				<span class="spinner" aria-hidden="true"></span>
				Guardando…
			{:else}
				{editingMonitor ? 'Guardar cambios' : 'Guardar monitor'}
			{/if}
		</button>
	</div>
</form>

<style>
	.add-form {
		padding: 24px;
		background: var(--m-surface);
		border: 1px solid var(--border-default);
		border-radius: 8px;
		display: flex;
		flex-direction: column;
		gap: 16px;
	}

	.form-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}

	.form-header h2 {
		margin: 0;
	}

	.form-header + .prefill-note {
		margin-top: -8px;
	}

	.prefill-note {
		margin: 0;
		font-size: 12px;
		color: var(--m-sub-tx);
	}

	.icon-button {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		border: 0;
		background: none;
		padding: 4px;
		color: var(--fg-2);
		font-size: 20px;
		cursor: pointer;
	}

	/* Two columns at most (Nombre | URL, Tipo | Ambiente), one on narrow
	   screens. */
	.form-grid {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(max(260px, calc(50% - 8px)), 1fr));
		gap: 16px;
		align-items: start;
	}

	.field {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}

	label,
	.field-label {
		font-size: 14px;
		font-weight: 600;
	}

	.optional {
		font-weight: 400;
		color: var(--fg-2);
	}

	.help {
		font-size: 12px;
		color: var(--fg-2);
	}

	.field-error {
		font-size: 12px;
		color: var(--m-bad-tx);
	}

	input,
	textarea {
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

	textarea {
		height: auto;
		padding: 10px 12px;
		resize: vertical;
	}

	input:focus,
	textarea:focus {
		border: 2px solid var(--primary-500);
	}

	input:focus {
		padding: 0 11px;
	}

	textarea:focus {
		padding: 9px 11px;
	}

	.field-check {
		display: flex;
		align-items: center;
		gap: 8px;
	}

	.field-check input {
		width: 18px;
		height: 18px;
		padding: 0;
		margin: 0;
		flex-shrink: 0;
		accent-color: var(--primary-500);
		cursor: pointer;
	}

	.field-check input:focus-visible {
		outline: 2px solid var(--primary-500);
		outline-offset: 2px;
	}

	.field-check label {
		font-weight: 400;
		cursor: pointer;
	}

	.quiet {
		display: flex;
		flex-direction: column;
		gap: 6px;
		min-width: 0;
		margin: 0;
		padding: 0;
		border: 0;
	}

	.quiet legend {
		padding: 0;
		margin-bottom: 6px;
		font-size: 14px;
		font-weight: 600;
	}

	.quiet-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
	}

	/* Wide enough for a 12-hour browser locale ("10:00 p. m.") plus the
	   picker icon. */
	.quiet-row input {
		width: 180px;
	}

	.link-button {
		border: 0;
		background: none;
		padding: 4px;
		color: var(--primary-500);
		font: inherit;
		font-size: 14px;
		font-weight: 600;
		cursor: pointer;
		text-decoration: underline;
	}

	.visually-hidden {
		position: absolute;
		width: 1px;
		height: 1px;
		margin: -1px;
		padding: 0;
		overflow: hidden;
		clip-path: inset(50%);
		white-space: nowrap;
		border: 0;
	}

	input:disabled {
		opacity: 0.6;
		cursor: not-allowed;
	}

	.segmented {
		display: flex;
		height: 44px;
		box-sizing: border-box;
		padding: 3px;
		gap: 2px;
		border: 1px solid var(--border-default);
		border-radius: 4px;
		background: var(--bg-app);
	}

	.segmented-option {
		flex: 1;
		border: 0;
		border-radius: 2px;
		background: transparent;
		color: var(--fg-2);
		font-size: 14px;
		font-weight: 700;
		white-space: nowrap;
		cursor: pointer;
	}

	.segmented-option.active {
		background: var(--m-ink);
		color: var(--m-surface);
	}

	.form-error {
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: 14px;
		color: var(--m-bad-tx);
		margin: 0;
	}

	.form-actions {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
	}

	.form-actions button {
		height: 40px;
		padding: 0 16px;
		border: 0;
		border-radius: 4px;
		font-size: 14px;
		font-weight: 700;
		cursor: pointer;
	}

	.form-actions button:disabled {
		opacity: 0.6;
		cursor: not-allowed;
	}

	.ghost {
		background: none;
		color: var(--m-ink);
	}

	.primary {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		padding: 0 20px;
		background: var(--primary-500);
		color: #fff;
	}

	.primary:hover:not(:disabled) {
		background: var(--primary-700);
	}

	/* While saving, the button shows progress rather than "not allowed". */
	.form-actions .primary:disabled {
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

	/* No motion: the "Guardando…" text alone says it is working. */
	@media (prefers-reduced-motion: reduce) {
		.spinner {
			display: none;
		}
	}
</style>
