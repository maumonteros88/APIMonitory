import { describe, expect, it } from 'vitest';
import {
	QUIET_HOURS_EQUAL_ERROR,
	QUIET_HOURS_INCOMPLETE_ERROR,
	alertsLabel,
	isInQuietHours,
	parseQuietHours
} from './quietHours';

describe('parseQuietHours', () => {
	it('treats two empty fields as no window', () => {
		expect(parseQuietHours('', '')).toEqual({ ok: true, value: null });
		expect(parseQuietHours('  ', '')).toEqual({ ok: true, value: null });
	});

	it('accepts a same-day and an overnight window', () => {
		expect(parseQuietHours('09:30', '17:00')).toEqual({ ok: true, value: { from: '09:30', to: '17:00' } });
		expect(parseQuietHours('22:00', '06:00')).toEqual({ ok: true, value: { from: '22:00', to: '06:00' } });
		expect(parseQuietHours('00:00', '23:59')).toEqual({ ok: true, value: { from: '00:00', to: '23:59' } });
	});

	it('needs both edges or neither', () => {
		expect(parseQuietHours('22:00', '')).toEqual({ ok: false, error: QUIET_HOURS_INCOMPLETE_ERROR });
		expect(parseQuietHours('', '06:00')).toEqual({ ok: false, error: QUIET_HOURS_INCOMPLETE_ERROR });
	});

	it('rejects values that are not HH:MM', () => {
		for (const bad of ['24:00', '12:60', '9:05', '0905', 'ab:cd', '22:00:00']) {
			expect(parseQuietHours(bad, '06:00')).toEqual({ ok: false, error: QUIET_HOURS_INCOMPLETE_ERROR });
		}
	});

	it('rejects equal edges', () => {
		expect(parseQuietHours('06:00', '06:00')).toEqual({ ok: false, error: QUIET_HOURS_EQUAL_ERROR });
	});
});

describe('isInQuietHours', () => {
	const at = (h: number, m: number) => new Date(2026, 11, 2, h, m);

	it('is half-open on a same-day window', () => {
		const q = { from: '09:30', to: '17:00' };
		expect(isInQuietHours(q, at(9, 29))).toBe(false);
		expect(isInQuietHours(q, at(9, 30))).toBe(true);
		expect(isInQuietHours(q, at(16, 59))).toBe(true);
		expect(isInQuietHours(q, at(17, 0))).toBe(false);
	});

	it('crosses midnight', () => {
		const q = { from: '22:00', to: '06:00' };
		expect(isInQuietHours(q, at(21, 59))).toBe(false);
		expect(isInQuietHours(q, at(22, 0))).toBe(true);
		expect(isInQuietHours(q, at(0, 0))).toBe(true);
		expect(isInQuietHours(q, at(5, 59))).toBe(true);
		expect(isInQuietHours(q, at(6, 0))).toBe(false);
		expect(isInQuietHours(q, at(12, 0))).toBe(false);
	});
});

describe('alertsLabel', () => {
	it('says alerts are off', () => {
		expect(alertsLabel(false, null)).toBe('Avisos de Slack desactivados');
		expect(alertsLabel(false, { from: '22:00', to: '06:00' })).toBe('Avisos de Slack desactivados');
	});

	it('says alerts are on', () => {
		expect(alertsLabel(true, null)).toBe('Avisos de Slack activados');
	});

	it('names the quiet window', () => {
		const q = { from: '22:00', to: '06:00' };
		expect(alertsLabel(true, q)).toBe('Avisos de Slack activados, salvo de 22:00 a 06:00');
		expect(alertsLabel(true, q, true)).toBe('Avisos de Slack activados, salvo de 22:00 a 06:00 (ahora en pausa)');
	});
});
