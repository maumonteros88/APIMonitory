<script lang="ts">
	import { ENV_LABELS, MATRIX_ENVS, type EnvFilter } from '$lib/grouping';
	import type { View } from '$lib/views';
	import VeilLoader from './VeilLoader.svelte';

	// Stands in for the status banner and the current view until the first
	// monitors response. It copies the real markup's boxes (MonitorList and
	// MonitorRow, MonitorBoard's matrix and cards, ChartView and LatencyCard)
	// so nothing jumps when the data arrives: every text line, bar strip and
	// segment is a veil; buttons are empty outlines. The counts are fixed:
	// this is a hint of the layout, not of how many monitors exist.
	let {
		view,
		env,
		twoColumns = false,
		withScope = false
	}: { view: View; env: EnvFilter; twoColumns?: boolean; withScope?: boolean } = $props();

	const LIST_ROWS = 6;
	const LIST_ROWS_PER_CARD = 4;
	const BOARD_CARDS = 6;
	const MATRIX_ROWS = 3;
	const CHART_CARDS = 4;
</script>

<!-- A text line or block: a veil of a fixed size. -->
{#snippet line(width: string, height: number, dot = 3)}
	<span class="line" style:width style:height="{height}px">
		<VeilLoader {dot} radius={Math.min(4, height / 2)} feather={3} />
	</span>
{/snippet}

<!-- The period / range selector: its label and its segmented control. -->
{#snippet periodPicker(labelWidth: string, boxWidth: string, height: number)}
	<div class="picker">
		{@render line(labelWidth, 15)}
		<span class="ghost" style:width={boxWidth} style:height="{height}px"></span>
	</div>
{/snippet}

{#snippet listRow(stacked: boolean)}
	<div class="row" class:stacked>
		<div class="name-cell">
			<span class="dot"></span>
			{@render line('140px', 18)}
			{@render line('43px', 20)}
		</div>
		<div class="bars-cell">{@render line('100%', stacked ? 20 : 24)}</div>
		<div class="uptime">{@render line('64px', 18)}</div>
		<span class="menu"></span>
	</div>
{/snippet}

{#snippet groupHeader()}
	<div class="group-header">
		{@render line('110px', 22)}
		{@render line('190px', 15)}
		<span class="spacer"></span>
		<span class="ghost square"></span>
		<span class="ghost square"></span>
	</div>
{/snippet}

<div class="skeleton" aria-busy="true">
	<span class="visually-hidden" role="status">Cargando monitores…</span>

	<!-- StatusBanner: the banner, then its one-line summary. -->
	<div class="banner-group" aria-hidden="true">
		<div class="banner">
			<span class="dot"></span>
			{@render line('220px', 20)}
		</div>
		{@render line('320px', 15)}
	</div>

	{#if view === 'board'}
		<div class="board" aria-hidden="true">
			<div class="toolbar">
				{@render line('290px', 15)}
				{@render periodPicker('190px', '200px', 32)}
			</div>

			{#if env === 'all'}
				<!-- MonitorBoard's services x environments matrix. -->
				<div class="matrix" style:--env-cols={MATRIX_ENVS.length}>
					<div class="matrix-row matrix-head">
						<span>Servicio</span>
						{#each MATRIX_ENVS as column (column)}
							<span>{ENV_LABELS[column].toUpperCase()}</span>
						{/each}
					</div>
					{#each { length: MATRIX_ROWS }, i (i)}
						<div class="matrix-row">
							<div class="matrix-service">
								<div class="matrix-service-head">
									{@render line('104px', 21)}
									<span class="ghost square"></span>
								</div>
								{@render line('72px', 15)}
							</div>
							{#each MATRIX_ENVS as column (column)}
								<div class="segments">
									<span class="segment">
										<VeilLoader dot={4} radius={4} feather={4} />
									</span>
									<span class="segment">
										<VeilLoader dot={4} radius={4} feather={4} />
									</span>
								</div>
							{/each}
						</div>
					{/each}
				</div>
			{:else}
				<!-- MonitorBoard's cards: a header, then the Front and API segments. -->
				<div class="cards">
					{#each { length: BOARD_CARDS }, i (i)}
						<div class="board-card">
							<div class="card-header">
								{@render line('116px', 22)}
								{@render line('72px', 15)}
								<span class="spacer"></span>
								<span class="ghost square"></span>
							</div>
							<span class="card-segment">
								<VeilLoader dot={4} radius={4} feather={4} />
							</span>
							<span class="card-segment">
								<VeilLoader dot={4} radius={4} feather={4} />
							</span>
						</div>
					{/each}
				</div>
			{/if}
		</div>
	{:else if view === 'chart'}
		<div class="chart" aria-hidden="true">
			<div class="toolbar chart-toolbar">
				<div class="titles">
					{@render line('150px', 21)}
					{@render line('260px', 15)}
				</div>
				<div class="picker">
					{@render line('300px', 15)}
					<span class="ghost" style:width="200px" style:height="36px"></span>
				</div>
			</div>

			<div class="chart-group">
				<div class="chart-group-head">
					<span class="dot"></span>
					{@render line('130px', 22)}
					{@render line('70px', 15)}
				</div>
				<div class="chart-cards">
					{#each { length: CHART_CARDS }, i (i)}
						<!-- LatencyCard: badge, summary and "Ver tabla", then the plot. -->
						<div class="chart-card">
							<div class="card-header">
								{@render line('43px', 20)}
								{@render line('220px', 15)}
								<span class="spacer"></span>
								<span class="ghost" style:width="77px" style:height="28px"></span>
							</div>
							<span class="plot">
								<VeilLoader dot={5} radius={4} feather={6} />
							</span>
						</div>
					{/each}
				</div>
			</div>
		</div>
	{:else}
		<!-- MonitorList: toolbar, then one group per card (side by side in the
		     multi-column layout, with the header inside the card). -->
		<section class="list" aria-hidden="true">
			<div class="toolbar">
				{#if withScope}{@render line('300px', 18)}{:else}<span></span>{/if}
				{@render periodPicker('190px', '200px', 32)}
			</div>

			{#if twoColumns}
				<div class="group-grid">
					{#each { length: 3 }, c (c)}
						<div class="rows">
							{@render groupHeader()}
							{#each { length: LIST_ROWS_PER_CARD }, i (i)}
								{@render listRow(true)}
							{/each}
						</div>
					{/each}
				</div>
			{:else}
				{@render groupHeader()}
				<div class="rows">
					{#each { length: LIST_ROWS }, i (i)}
						{@render listRow(false)}
					{/each}
				</div>
			{/if}
		</section>
	{/if}
</div>

<style>
	/* Same rhythm as the page's .content column. */
	.skeleton {
		display: flex;
		flex-direction: column;
		gap: 32px;
	}

	.line {
		display: block;
		flex: none;
		max-width: 100%;
	}

	/* An empty button or segmented control. */
	.ghost {
		display: block;
		flex: none;
		box-sizing: border-box;
		border: 1px solid var(--border-default);
		border-radius: 4px;
		background: var(--m-surface);
	}

	.ghost.square {
		width: 32px;
		height: 32px;
	}

	.dot {
		flex: none;
		width: 10px;
		height: 10px;
		border-radius: 50%;
		background: var(--m-soft);
	}

	.spacer {
		flex: 1;
	}

	.picker {
		display: flex;
		align-items: center;
		gap: 10px;
	}

	.toolbar {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px 16px;
		flex-wrap: wrap;
		min-height: 32px;
	}

	/* ---- StatusBanner ---- */
	.banner-group {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	.banner {
		display: flex;
		align-items: center;
		gap: 12px;
		box-sizing: border-box;
		height: 58px;
		padding: 16px 20px;
		border: 1px solid var(--border-default);
		border-radius: 8px;
		background: var(--m-surface);
	}

	/* ---- MonitorList / MonitorRow ---- */
	.list {
		display: flex;
		flex-direction: column;
		gap: 12px;
	}

	.group-header {
		display: flex;
		align-items: center;
		gap: 12px;
		min-height: 32px;
	}

	.group-grid {
		display: grid;
		/* Same columns as MonitorList: two, or three on very wide screens. */
		grid-template-columns: repeat(auto-fill, minmax(600px, 1fr));
		gap: 16px;
		align-items: start;
	}

	.rows {
		background: var(--m-surface);
		border: 1px solid var(--border-default);
		border-radius: 8px;
		overflow: hidden;
	}

	/* Inside a two-column card the header sits in the card. */
	.group-grid .group-header {
		padding: 12px 12px 12px 16px;
	}

	.rows > * + * {
		border-top: 1px solid var(--border-subtle);
	}

	.row {
		display: grid;
		grid-template-columns: 240px minmax(0, 1fr) 72px 32px;
		gap: 16px;
		align-items: center;
		padding: 14px 16px;
		min-height: 32px;
	}

	.name-cell {
		display: flex;
		align-items: center;
		gap: 8px;
		min-width: 0;
	}

	.row.stacked {
		grid-template-columns: minmax(0, 1fr) auto 32px;
		grid-template-areas:
			'name uptime menu'
			'bars bars bars';
		column-gap: 12px;
		row-gap: 8px;
		padding: 12px 12px 14px 16px;
	}

	.stacked .name-cell {
		grid-area: name;
	}

	.stacked .bars-cell {
		grid-area: bars;
	}

	.stacked .uptime {
		grid-area: uptime;
	}

	.stacked .menu {
		grid-area: menu;
	}

	.menu {
		width: 32px;
		height: 32px;
	}

	/* ---- MonitorBoard ---- */
	.board {
		display: flex;
		flex-direction: column;
		gap: 24px;
	}

	.matrix {
		background: var(--m-surface);
		border: 1px solid var(--border-default);
		border-radius: 8px;
		padding: 0 16px;
	}

	.matrix-row {
		display: grid;
		grid-template-columns: 168px repeat(var(--env-cols), minmax(0, 1fr));
		gap: 8px;
		padding: 12px 0;
	}

	.matrix-row + .matrix-row {
		border-top: 1px solid var(--border-subtle);
	}

	.matrix-head {
		font-size: 12px;
		font-weight: 600;
		letter-spacing: 0.04em;
		color: var(--fg-2);
	}

	.matrix-service {
		display: flex;
		flex-direction: column;
		gap: 6px;
		padding-top: 6px;
		min-width: 0;
	}

	.matrix-service-head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 8px;
	}

	/* A cell: the Front and API segments, 2px apart. */
	.segments {
		display: flex;
		flex-direction: column;
		gap: 2px;
		height: 106px;
	}

	.segment {
		display: block;
		flex: 1;
	}

	.cards {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
		gap: 8px;
	}

	.board-card {
		display: flex;
		flex-direction: column;
		gap: 2px;
		background: var(--m-surface);
		border: 1px solid var(--border-default);
		border-radius: 8px;
		overflow: hidden;
	}

	.card-header {
		display: flex;
		align-items: center;
		gap: 8px 10px;
	}

	.board-card .card-header {
		box-sizing: border-box;
		height: 56px;
		padding: 12px 16px;
	}

	.card-segment {
		display: block;
		height: 80px;
		padding: 0 4px;
	}

	.card-segment:last-child {
		padding-bottom: 4px;
	}

	/* ---- ChartView / LatencyCard ---- */
	.chart {
		display: flex;
		flex-direction: column;
		gap: 24px;
	}

	.chart-toolbar {
		min-height: 41px;
	}

	.titles {
		display: flex;
		flex-direction: column;
		gap: 4px;
	}

	.chart-group {
		display: flex;
		flex-direction: column;
		gap: 10px;
	}

	.chart-group-head {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 27px;
	}

	.chart-cards {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(440px, 100%), 1fr));
		gap: 16px;
	}

	.chart-card {
		display: flex;
		flex-direction: column;
		gap: 12px;
		padding: 16px;
		background: var(--m-surface);
		border: 1px solid var(--border-default);
		border-radius: 8px;
	}

	.chart-card .card-header {
		min-height: 28px;
	}

	.plot {
		display: block;
		height: 196px;
	}

	/* Narrow screens, as MonitorRow: the bars drop to their own line. */
	@media (max-width: 640px) {
		.row {
			grid-template-columns: minmax(0, 1fr) auto 32px;
			row-gap: 10px;
		}

		.bars-cell {
			grid-column: 1 / -1;
			grid-row: 2;
		}

		.group-grid {
			grid-template-columns: minmax(0, 1fr);
		}
	}

	.visually-hidden {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip: rect(0 0 0 0);
		white-space: nowrap;
	}
</style>
