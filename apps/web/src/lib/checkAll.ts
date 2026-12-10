import type { Monitor } from './api';

/** What "Verificar todas" shows when a run ends, in the toast's shape. */
export interface CheckAllSummary {
	tone: 'ok' | 'warn' | 'bad';
	title: string;
	detail: string;
}

/** Each monitor's last check time (null when it has none) at the moment of
 * the click. The API only answers 202 and publishes each result when its
 * check finishes, so a changed `lastCheck.at` is the only sign of progress. */
export function snapshotChecks(monitors: Monitor[]): Map<string, string | null> {
	return new Map(monitors.map((m) => [m.id, m.lastCheck?.at ?? null]));
}

/** How many of the monitors in the snapshot have reported since it was
 * taken. A monitor deleted in the meantime counts as done, and one created
 * after the click is ignored. */
export function checkAllProgress(
	baseline: Map<string, string | null>,
	monitors: Monitor[]
): { done: number; total: number } {
	const current = new Map(monitors.map((m) => [m.id, m.lastCheck?.at ?? null]));
	let done = 0;
	for (const [id, at] of baseline) {
		if (!current.has(id) || current.get(id) !== at) done++;
	}
	return { done, total: baseline.size };
}

function count(n: number, singular: string, plural: string): string {
	return `${n} ${n === 1 ? singular : plural}`;
}

/** The toast for a run in which every monitor reported: the current status
 * of the monitors that were in the snapshot and still exist. */
export function checkAllSummary(
	baseline: Map<string, string | null>,
	monitors: Monitor[]
): CheckAllSummary {
	const included = monitors.filter((m) => baseline.has(m.id));
	const down = included.filter((m) => m.status === 'down').length;
	const degraded = included.filter((m) => m.status === 'degraded').length;
	const pending = included.filter((m) => m.status === 'pending').length;

	const parts = [count(included.length, 'monitor', 'monitores')];
	if (down + degraded + pending === 0) {
		parts.push('todos operativos');
	} else {
		if (down > 0) parts.push(`${down} sin respuesta`);
		if (degraded > 0) parts.push(count(degraded, 'degradado', 'degradados'));
		if (pending > 0) parts.push(`${pending} sin verificar`);
	}

	const tone = down > 0 ? 'bad' : degraded > 0 ? 'warn' : 'ok';
	return { tone, title: 'Verificación completa', detail: parts.join(' · ') };
}

/** The toast for a run that hit its time limit with results still missing. */
export function checkAllTimeoutSummary(
	baseline: Map<string, string | null>,
	monitors: Monitor[]
): CheckAllSummary {
	const { done, total } = checkAllProgress(baseline, monitors);
	const missing = total - done;
	const lead = missing === 1 ? 'Falta' : 'Faltan';
	const tail = missing === 1 ? 'se va a actualizar solo' : 'se van a actualizar solos';
	return {
		tone: 'warn',
		title: 'No llegaron todos los resultados',
		detail: `${lead} ${missing} de ${total}; ${tail}.`
	};
}
