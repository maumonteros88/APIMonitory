import type { AlertsQuiet } from './api';

export const QUIET_HOURS_INCOMPLETE_ERROR = 'Completa la hora de inicio y la de fin, o deja ambas vacías';
export const QUIET_HOURS_EQUAL_ERROR = 'El inicio y el fin de la franja no pueden ser la misma hora';

export type QuietHoursParse = { ok: true; value: AlertsQuiet | null } | { ok: false; error: string };

const CLOCK = /^([01]\d|2[0-3]):([0-5]\d)$/;

/** Minutes since midnight for a strict "HH:MM", or null when it isn't one. */
function minutesOf(clock: string): number | null {
	const match = CLOCK.exec(clock);
	return match ? Number(match[1]) * 60 + Number(match[2]) : null;
}

/** Reads the quiet-hours fields (the value of two time inputs). Both empty
 * means no window; both set must be valid and different, the same rules the
 * API enforces. A window may cross midnight (22:00 to 06:00). */
export function parseQuietHours(from: string, to: string): QuietHoursParse {
	const start = from.trim();
	const end = to.trim();
	if (start === '' && end === '') return { ok: true, value: null };
	const fromMinutes = minutesOf(start);
	const toMinutes = minutesOf(end);
	if (fromMinutes === null || toMinutes === null) return { ok: false, error: QUIET_HOURS_INCOMPLETE_ERROR };
	if (fromMinutes === toMinutes) return { ok: false, error: QUIET_HOURS_EQUAL_ERROR };
	return { ok: true, value: { from: start, to: end } };
}

/** Whether the wall-clock time of `at` (in the browser's timezone) falls in
 * the half-open window [from, to). The server evaluates it in its own
 * timezone, so this is only a hint for the UI. */
export function isInQuietHours(quiet: AlertsQuiet, at: Date): boolean {
	const from = minutesOf(quiet.from);
	const to = minutesOf(quiet.to);
	if (from === null || to === null) return false;
	const now = at.getHours() * 60 + at.getMinutes();
	return from < to ? now >= from && now < to : now >= from || now < to;
}

/** The text for the Slack alerts indicator of a prod monitor. */
export function alertsLabel(alertsEnabled: boolean, quiet: AlertsQuiet | null, inQuietNow = false): string {
	if (!alertsEnabled) return 'Avisos de Slack desactivados';
	if (!quiet) return 'Avisos de Slack activados';
	const label = `Avisos de Slack activados, salvo de ${quiet.from} a ${quiet.to}`;
	return inQuietNow ? `${label} (ahora en pausa)` : label;
}
