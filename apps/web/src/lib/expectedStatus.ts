export const EXPECTED_STATUS_ERROR = 'El código esperado debe estar entre 200 y 299 o entre 400 y 599';

export type ExpectedStatusParse = { ok: true; value: number | null } | { ok: false; error: string };

/** Reads the "expected HTTP status" field. Empty means no expected status
 * (any 2xx counts as up); otherwise it must be an integer in 200-299 or
 * 400-599, the same range the API accepts (3xx can't be observed because the
 * probe follows redirects). */
export function parseExpectedStatus(raw: string): ExpectedStatusParse {
	const text = raw.trim();
	if (text === '') return { ok: true, value: null };
	if (!/^\d+$/.test(text)) return { ok: false, error: EXPECTED_STATUS_ERROR };
	const value = Number(text);
	const valid = (value >= 200 && value <= 299) || (value >= 400 && value <= 599);
	return valid ? { ok: true, value } : { ok: false, error: EXPECTED_STATUS_ERROR };
}

/** The warning shown for a monitor that treats a specific status as valid: it
 * has no health endpoint, so only that exact response means "up". */
export function expectedStatusWarning(code: number): string {
	return `Este monitor no usa un endpoint de health: se considera operativo solo si responde HTTP ${code}.`;
}
