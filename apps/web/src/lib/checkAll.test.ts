import { describe, expect, it } from 'vitest';
import type { Monitor } from './api';
import { checkAllProgress, checkAllSummary, checkAllTimeoutSummary, snapshotChecks } from './checkAll';

function monitor(id: string, at: string | null, status: Monitor['status'] = 'up'): Monitor {
	return {
		id,
		name: id,
		description: '',
		url: 'https://example.com',
		service: null,
		company: null,
		kind: 'api',
		environment: null,
		alertsEnabled: false,
		expectedStatus: null,
		alertsQuiet: null,
		status,
		checking: false,
		lastCheck: at === null ? null : ({ at } as Monitor['lastCheck']),
		commit: null,
		uptimePercent: null,
		history: []
	};
}

describe('snapshotChecks', () => {
	it('maps each id to its last check time, or null', () => {
		const snap = snapshotChecks([monitor('a', '2026-01-01T10:00:00Z'), monitor('b', null)]);
		expect(snap.get('a')).toBe('2026-01-01T10:00:00Z');
		expect(snap.get('b')).toBeNull();
		expect(snap.size).toBe(2);
	});
});

describe('checkAllProgress', () => {
	const t0 = '2026-01-01T10:00:00Z';
	const t1 = '2026-01-01T10:05:00Z';

	it('counts nothing done while every last check is unchanged', () => {
		const before = [monitor('a', t0), monitor('b', null)];
		expect(checkAllProgress(snapshotChecks(before), before)).toEqual({ done: 0, total: 2 });
	});

	it('counts a monitor whose last check time changed', () => {
		const baseline = snapshotChecks([monitor('a', t0), monitor('b', t0)]);
		expect(checkAllProgress(baseline, [monitor('a', t1), monitor('b', t0)])).toEqual({ done: 1, total: 2 });
	});

	it('counts a first-ever check as done', () => {
		const baseline = snapshotChecks([monitor('a', null)]);
		expect(checkAllProgress(baseline, [monitor('a', t1)])).toEqual({ done: 1, total: 1 });
	});

	it('counts a monitor deleted meanwhile as done', () => {
		const baseline = snapshotChecks([monitor('a', t0), monitor('b', t0)]);
		expect(checkAllProgress(baseline, [monitor('b', t0)])).toEqual({ done: 1, total: 2 });
	});

	it('ignores monitors created after the click', () => {
		const baseline = snapshotChecks([monitor('a', t0)]);
		expect(checkAllProgress(baseline, [monitor('a', t0), monitor('new', t1)])).toEqual({ done: 0, total: 1 });
	});
});

describe('checkAllSummary', () => {
	const ups = (n: number) => Array.from({ length: n }, (_, i) => monitor(`up${i}`, 't'));

	it('says everything is operational when nothing is wrong', () => {
		const list = ups(20);
		expect(checkAllSummary(snapshotChecks(list), list)).toEqual({
			tone: 'ok',
			title: 'Verificación completa',
			detail: '20 monitores · todos operativos'
		});
	});

	it('uses the singular for one monitor', () => {
		const list = ups(1);
		expect(checkAllSummary(snapshotChecks(list), list).detail).toBe('1 monitor · todos operativos');
	});

	it('is bad when any monitor is down, listing down before degraded', () => {
		const list = [...ups(17), monitor('d', 't', 'down'), monitor('g1', 't', 'degraded'), monitor('g2', 't', 'degraded')];
		expect(checkAllSummary(snapshotChecks(list), list)).toEqual({
			tone: 'bad',
			title: 'Verificación completa',
			detail: '20 monitores · 1 sin respuesta · 2 degradados'
		});
	});

	it('is warn when something is degraded and nothing is down', () => {
		const list = [...ups(2), monitor('g', 't', 'degraded')];
		expect(checkAllSummary(snapshotChecks(list), list)).toEqual({
			tone: 'warn',
			title: 'Verificación completa',
			detail: '3 monitores · 1 degradado'
		});
	});

	it('pluralizes down and mentions pending ones', () => {
		const list = [monitor('d1', 't', 'down'), monitor('d2', 't', 'down'), monitor('p', null, 'pending')];
		expect(checkAllSummary(snapshotChecks(list), list).detail).toBe(
			'3 monitores · 2 sin respuesta · 1 sin verificar'
		);
	});

	it('counts only the monitors from the snapshot', () => {
		const baseline = snapshotChecks(ups(2));
		const list = [...ups(2), monitor('late', 't', 'down')];
		expect(checkAllSummary(baseline, list)).toEqual({
			tone: 'ok',
			title: 'Verificación completa',
			detail: '2 monitores · todos operativos'
		});
	});
});

describe('checkAllTimeoutSummary', () => {
	it('says how many results are missing', () => {
		const before = [monitor('a', 'x'), monitor('b', 'x'), monitor('c', 'x')];
		const after = [monitor('a', 'y'), monitor('b', 'x'), monitor('c', 'x')];
		expect(checkAllTimeoutSummary(snapshotChecks(before), after)).toEqual({
			tone: 'warn',
			title: 'No llegaron todos los resultados',
			detail: 'Faltan 2 de 3; se van a actualizar solos.'
		});
	});

	it('uses the singular for one missing result', () => {
		const before = [monitor('a', 'x'), monitor('b', 'x')];
		const after = [monitor('a', 'y'), monitor('b', 'x')];
		expect(checkAllTimeoutSummary(snapshotChecks(before), after).detail).toBe(
			'Falta 1 de 2; se va a actualizar solo.'
		);
	});
});
