/** Columns of a card grid: as many columns at least minWidth wide as fit in
 * width with gap between them, at least one (a phone gets a single
 * full-width column). */
export function fitColumns(width: number, minWidth: number, gap: number): number {
	return Math.max(1, Math.floor((width + gap) / (minWidth + gap)));
}

/** Splits items into columns, keeping their order: each one goes to the
 * column that is shortest so far (the leftmost on a tie). A grid row is as
 * tall as its tallest card, so short cards leave holes under them; stacking
 * cards per column doesn't. heightOf only needs to be proportional to the
 * rendered height. */
export function placeInColumns<T>(items: T[], columns: number, heightOf: (item: T) => number): T[][] {
	const count = Math.max(1, Math.floor(columns));
	const placed: T[][] = Array.from({ length: count }, () => []);
	const heights: number[] = new Array(count).fill(0);
	for (const item of items) {
		let target = 0;
		for (let i = 1; i < count; i++) {
			if (heights[i] < heights[target]) target = i;
		}
		placed[target].push(item);
		heights[target] += heightOf(item);
	}
	return placed;
}

/** A stretch of a layout: items split into columns, or one wide item that
 * takes the full width. */
export type Run<T> = { wide: false; columns: T[][] } | { wide: true; item: T };

/** Lays items out top to bottom in order. A wide item (isWide) takes the full
 * width on its own; each stretch of narrow items between wide ones is split
 * into columns with placeInColumns. With a single column nothing is wide. */
export function placeInRuns<T>(
	items: T[],
	columns: number,
	heightOf: (item: T) => number,
	isWide: (item: T) => boolean
): Run<T>[] {
	const runs: Run<T>[] = [];
	let narrow: T[] = [];
	const flush = () => {
		if (narrow.length === 0) return;
		runs.push({ wide: false, columns: placeInColumns(narrow, columns, heightOf) });
		narrow = [];
	};
	for (const item of items) {
		if (columns > 1 && isWide(item)) {
			flush();
			runs.push({ wide: true, item });
		} else {
			narrow.push(item);
		}
	}
	flush();
	return runs;
}
