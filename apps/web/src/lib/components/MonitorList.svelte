<script lang="ts">
	import type { Monitor } from '$lib/api';
	import { groupByCompany, type CompanyIndex, type CompanySection } from '$lib/companies';
	import { groupByService, groupMeta, type ServiceGroup } from '$lib/grouping';
	import { fitColumns, placeInColumns, placeInRuns } from '$lib/masonry';
	import type { Period } from '$lib/period';
	import AssignCompanyButton from './AssignCompanyButton.svelte';
	import Icon from './Icon.svelte';
	import MonitorRow from './MonitorRow.svelte';
	import PeriodSelect from './PeriodSelect.svelte';

	// monitors already carry the selected period's history and uptime.
	// twoColumns turns each service group into a card in a two-column grid
	// with stacked rows; scopeTitle (wide layout only) names what is shown.
	// companies (built from every monitor, not just these) puts the service
	// groups under company sections; while it is not enabled the list is
	// exactly the plain one.
	let {
		monitors,
		companies,
		showEnv,
		days,
		twoColumns,
		scopeTitle = null,
		onDaysChange,
		onAddToService,
		onAssignCompany,
		onCheck,
		onEdit,
		onDelete
	}: {
		monitors: Monitor[];
		companies: CompanyIndex;
		showEnv: boolean;
		days: Period;
		twoColumns: boolean;
		scopeTitle?: string | null;
		onDaysChange: (days: Period) => void;
		onAddToService: (service: string) => void;
		onAssignCompany: (service: string) => void;
		onCheck: (id: string) => void;
		onEdit: (monitor: Monitor) => void;
		onDelete: (id: string) => void;
	} = $props();

	const groups = $derived(groupByService(monitors));
	const layout = $derived(
		companies.enabled ? groupByCompany(groups, companies, (group) => group.monitors.length) : null
	);

	// In the wide layout each service card goes to the shortest of the columns
	// that fit, so a short one leaves no hole under it the way grid rows did.
	// With companies, a company with one service is one such card; one with
	// more takes the full width and splits its services into columns. 600px is
	// the canvas's minimum card width.
	const CARD_MIN_WIDTH = 600;
	const COLUMN_GAP = 16;
	let viewWidth = $state(0);
	const columns = $derived(twoColumns ? fitColumns(viewWidth, CARD_MIN_WIDTH, COLUMN_GAP) : 1);
	// Rough rendered heights in px (header plus one stacked row per monitor);
	// only their proportions matter for picking the shortest column.
	function groupHeight(group: ServiceGroup): number {
		return 74 + 87 * group.monitors.length;
	}
	function companyHeight(list: ServiceGroup[]): number {
		return 71 + list.reduce((sum, group) => sum + groupHeight(group), 0);
	}
	const companyRuns = $derived(
		layout
			? placeInRuns(
					layout.sections,
					columns,
					(section) => companyHeight(section.items),
					(section) => section.items.length > 1
				)
			: []
	);
</script>

{#snippet serviceGroups(list: ServiceGroup[])}
	<div class="columns" style="--columns: {columns}">
		{#each placeInColumns(list, columns, groupHeight) as column, i (i)}
			<div class="group-stack" class:two-columns={twoColumns}>
				{#each column as group (group.service ?? '')}
					{@render groupCard(group)}
				{/each}
			</div>
		{/each}
	</div>
{/snippet}

{#snippet groupCard(group: ServiceGroup)}
	<section class="group" class:card={twoColumns}>
		<div class="group-header">
			<svelte:element
				this={layout ? 'h3' : 'h2'}
				class="group-title"
				class:unassigned={group.service === null}
			>
				{group.service ?? 'Sin servicio'}
			</svelte:element>
			<span class="group-meta">{groupMeta(group)}</span>
			{#if group.service !== null}
				{@const service = group.service}
				<AssignCompanyButton {service} onAssign={onAssignCompany} />
				<button
					type="button"
					class="add-button"
					aria-label="Agregar monitor a {service}"
					title="Agregar monitor a {service}"
					onclick={() => onAddToService(service)}
				>
					<Icon name="add-line" size={18} />
				</button>
			{/if}
		</div>
		<div class="rows">
			{#each group.monitors as monitor (monitor.id)}
				<MonitorRow {monitor} {showEnv} stacked={twoColumns} {onCheck} {onEdit} {onDelete} />
			{/each}
		</div>
	</section>
{/snippet}

{#snippet company(section: CompanySection<ServiceGroup>, wide: boolean)}
	<section class="company-section">
		<div class="company-header">
			<h2 class="company-title" class:unassigned={section.company === null}>
				{section.company ?? 'Sin empresa'}
			</h2>
			<span class="group-meta">{section.meta}</span>
		</div>
		{#if wide}
			{@render serviceGroups(section.items)}
		{:else}
			<div class="group-stack" class:two-columns={twoColumns}>
				{#each section.items as group (group.service ?? '')}
					{@render groupCard(group)}
				{/each}
			</div>
		{/if}
	</section>
{/snippet}

<section class="groups" bind:clientWidth={viewWidth}>
	<div class="list-toolbar" class:with-title={scopeTitle !== null}>
		{#if scopeTitle !== null}<span class="scope-title">{scopeTitle}</span>{/if}
		<PeriodSelect value={days} onChange={onDaysChange} />
	</div>
	{#if layout}
		<div class="company-list">
			{#each companyRuns as run, r (r)}
				{#if run.wide}
					{@render company(run.item, true)}
				{:else}
					<div class="columns" style="--columns: {columns}">
						{#each run.columns as column, i (i)}
							<div class="company-stack">
								{#each column as section (section.company ?? '')}
									{@render company(section, false)}
								{/each}
							</div>
						{/each}
					</div>
				{/if}
			{/each}
			{#if layout.noService.length > 0}
				{@render serviceGroups(layout.noService)}
			{/if}
		</div>
	{:else}
		{@render serviceGroups(groups)}
	{/if}
</section>

<style>
	.groups {
		display: flex;
		flex-direction: column;
		gap: 12px;
	}

	.list-toolbar {
		display: flex;
		justify-content: flex-end;
		align-items: center;
		gap: 12px 16px;
		flex-wrap: wrap;
	}

	.list-toolbar.with-title {
		justify-content: space-between;
	}

	.scope-title {
		font-size: 14px;
		font-weight: 700;
	}

	/* As many columns as fit (one in the narrow layout); each holds a stack. */
	.columns {
		display: grid;
		grid-template-columns: repeat(var(--columns), minmax(0, 1fr));
		gap: 16px;
		align-items: start;
	}

	.group-stack {
		display: flex;
		flex-direction: column;
		gap: 24px;
		min-width: 0;
	}

	.group-stack.two-columns {
		gap: 16px;
	}

	.company-stack {
		display: flex;
		flex-direction: column;
		gap: 32px;
		min-width: 0;
	}

	.group {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	.group-header {
		display: flex;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
	}

	.group-title,
	.company-title {
		margin: 0;
		font-size: 18px;
		font-weight: 700;
		line-height: 1.5;
	}

	.group-title.unassigned,
	.company-title.unassigned {
		color: var(--fg-2);
	}

	.company-list {
		display: flex;
		flex-direction: column;
		gap: 32px;
	}

	.company-section {
		display: flex;
		flex-direction: column;
		gap: 12px;
	}

	.company-header {
		display: flex;
		align-items: baseline;
		gap: 12px;
		flex-wrap: wrap;
	}

	.company-header .group-meta {
		flex: none;
	}

	.group-meta {
		flex: 1;
		font-size: 12px;
		color: var(--fg-2);
	}

	.add-button {
		width: 32px;
		height: 32px;
		display: flex;
		align-items: center;
		justify-content: center;
		flex-shrink: 0;
		padding: 0;
		border: 1px solid var(--border-default);
		border-radius: 4px;
		background: var(--m-surface);
		color: var(--m-ink);
		cursor: pointer;
	}

	.add-button:hover {
		background: var(--m-soft);
	}

	.rows {
		background: var(--m-surface);
		border: 1px solid var(--border-default);
		border-radius: 8px;
	}

	.rows > :global(* + *) {
		border-top: 1px solid var(--border-subtle);
	}

	/* No overflow: hidden here: the name tooltip and the actions menu
	   overflow the card on purpose. */
	.group.card {
		gap: 0;
		background: var(--m-surface);
		border: 1px solid var(--border-default);
		border-radius: 8px;
	}

	.card .group-header {
		padding: 12px 12px 12px 16px;
	}

	.card .group-title {
		font-size: 16px;
	}

	.card .rows {
		border: 0;
		border-top: 1px solid var(--border-subtle);
		border-radius: 0;
		background: none;
	}
</style>
