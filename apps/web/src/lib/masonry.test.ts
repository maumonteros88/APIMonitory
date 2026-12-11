import { describe, expect, it } from 'vitest';
import { fitColumns, placeInColumns, placeInRuns, type Run } from './masonry';

describe('fitColumns', () => {
	// N columns of 300 px with 16 px gaps need 300N + 16(N - 1) px.
	it.each([
		[0, 1],
		[375, 1],
		[615, 1],
		[616, 2],
		[931, 2],
		[932, 3],
		[1247, 3],
		[1248, 4]
	])('fits %i px into %i columns of 300 px', (width, columns) => {
		expect(fitColumns(width, 300, 16)).toBe(columns);
	});

	it('uses the given minimum width', () => {
		expect(fitColumns(1215, 600, 16)).toBe(1);
		expect(fitColumns(1216, 600, 16)).toBe(2);
	});
});

describe('placeInColumns', () => {
	const item = (name: string, height: number) => ({ name, height });
	const names = (columns: { name: string }[][]) => columns.map((column) => column.map((i) => i.name));
	const place = (items: { name: string; height: number }[], columns: number) =>
		names(placeInColumns(items, columns, (i) => i.height));

	it('puts one item per column while there is room', () => {
		const items = [item('a', 1), item('b', 1), item('c', 3), item('d', 1)];
		expect(place(items, 4)).toEqual([['a'], ['b'], ['c'], ['d']]);
	});

	it('sends each item to the shortest column, the leftmost on a tie', () => {
		const items = [item('a', 1), item('b', 1), item('c', 3), item('d', 1)];
		expect(place(items, 2)).toEqual([
			['a', 'c'],
			['b', 'd']
		]);
	});

	it('fills the hole under a short item instead of starting a new row', () => {
		const items = [item('lento', 1), item('pagos', 6), item('portal', 6), item('reportes', 6), item('otros', 2)];
		expect(place(items, 3)).toEqual([['lento', 'reportes'], ['pagos', 'otros'], ['portal']]);
	});

	it('keeps the order in a single column', () => {
		const items = [item('a', 5), item('b', 1), item('c', 2)];
		expect(place(items, 1)).toEqual([['a', 'b', 'c']]);
	});

	it('returns empty columns for no items', () => {
		expect(place([], 3)).toEqual([[], [], []]);
	});
});

describe('placeInRuns', () => {
	const item = (name: string, size: number) => ({ name, size });
	const items = [item('a', 1), item('b', 1), item('c', 3), item('d', 1)];
	const describeRuns = (runs: Run<{ name: string }>[]) =>
		runs.map((run) => (run.wide ? run.item.name : run.columns.map((column) => column.map((i) => i.name))));
	const runs = (columns: number) =>
		describeRuns(
			placeInRuns(
				items,
				columns,
				(i) => i.size,
				(i) => i.size > 1
			)
		);

	it('gives a wide item the full width and splits the narrow stretches around it', () => {
		expect(runs(2)).toEqual([[['a'], ['b']], 'c', [['d'], []]]);
	});

	it('keeps everything in one stack with a single column', () => {
		expect(runs(1)).toEqual([[['a', 'b', 'c', 'd']]]);
	});

	it('returns no runs for no items', () => {
		expect(placeInRuns([], 3, () => 1, () => true)).toEqual([]);
	});
});
