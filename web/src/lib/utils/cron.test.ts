import { describe, expect, it } from 'bun:test';
import { buildCronFromBuilder, describeCron, parseCronToBuilder, validateCron } from './cron';

describe('cron utilities', () => {
	it('describes common schedules in plain English', () => {
		expect(describeCron('0 3 * * *').description).toBe('Runs every day at 03:00');
		expect(describeCron('0 */6 * * *').description).toBe('Runs every 6 hours at minute 00');
		expect(describeCron('30 2 * * 0').description).toBe('Runs every Sunday at 02:30');
		expect(describeCron('0 0 1 * *').description).toBe('Runs monthly on day 1 at 00:00');
		expect(describeCron('15 * * * *').description).toBe('Runs every hour at minute 15');
	});

	it('rejects invalid expressions', () => {
		expect(validateCron('0 3 * *')).not.toBeNull();
		expect(validateCron('99 3 * * *')).not.toBeNull();
		expect(describeCron('bad cron').valid).toBe(false);
	});

	it('round-trips builder state and cron strings', () => {
		const expr = buildCronFromBuilder({
			frequency: 'weekly',
			minute: 30,
			hour: 4,
			intervalHours: 6,
			dayOfWeek: 5,
			dayOfMonth: 1
		});
		expect(expr).toBe('30 4 * * 5');
		const parsed = parseCronToBuilder(expr);
		expect(parsed.frequency).toBe('weekly');
		expect(parsed.hour).toBe(4);
		expect(parsed.minute).toBe(30);
		expect(parsed.dayOfWeek).toBe(5);
	});
});
