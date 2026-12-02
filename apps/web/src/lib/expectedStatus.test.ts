import { describe, expect, it } from 'vitest';
import { EXPECTED_STATUS_ERROR, expectedStatusWarning, parseExpectedStatus } from './expectedStatus';

describe('parseExpectedStatus', () => {
	it('treats an empty field as no expected status', () => {
		expect(parseExpectedStatus('')).toEqual({ ok: true, value: null });
		expect(parseExpectedStatus('   ')).toEqual({ ok: true, value: null });
	});

	it('accepts 200-299 and 400-599', () => {
		for (const code of ['200', '204', '299', '400', '401', '503', '599']) {
			expect(parseExpectedStatus(code)).toEqual({ ok: true, value: Number(code) });
		}
	});

	it('ignores the spaces around the number', () => {
		expect(parseExpectedStatus(' 401 ')).toEqual({ ok: true, value: 401 });
	});

	it('rejects everything else', () => {
		for (const text of ['0', '100', '199', '300', '302', '399', '600', '-401', '401.5', '4e2', 'abc', '40 1']) {
			expect(parseExpectedStatus(text)).toEqual({ ok: false, error: EXPECTED_STATUS_ERROR });
		}
	});
});

describe('expectedStatusWarning', () => {
	it('names the code that counts as up', () => {
		expect(expectedStatusWarning(401)).toBe(
			'Este monitor no usa un endpoint de health: se considera operativo solo si responde HTTP 401.'
		);
	});
});
