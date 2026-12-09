import { listSeparator, t } from '../i18n';

export type CronMode = 'hourly' | 'daily' | 'weekly' | 'monthly';
export type BasicCron = { mode: CronMode; minute: number; hour: number; days: number[] };
const WEEKDAY_KEYS = [
  'triggers.cron.weekday.0',
  'triggers.cron.weekday.1',
  'triggers.cron.weekday.2',
  'triggers.cron.weekday.3',
  'triggers.cron.weekday.4',
  'triggers.cron.weekday.5',
  'triggers.cron.weekday.6',
] as const;
const WEEKLY_LEAD_KEYS = [
  'triggers.cron.weeklyLead.0',
  'triggers.cron.weeklyLead.1',
  'triggers.cron.weeklyLead.2',
  'triggers.cron.weeklyLead.3',
  'triggers.cron.weeklyLead.4',
  'triggers.cron.weeklyLead.5',
  'triggers.cron.weeklyLead.6',
] as const;
const ADVANCED_FIELD_KEYS = [
  'triggers.cron.field.minute',
  'triggers.cron.field.hour',
  'triggers.cron.field.day',
  'triggers.cron.field.month',
  'triggers.cron.field.weekday',
] as const;
const pad = (value: number) => String(value).padStart(2, '0');
function numberField(value: string, min: number, max: number) {
  if (!/^\d{1,2}$/.test(value)) return undefined;
  const n = Number(value);
  return n >= min && n <= max ? n : undefined;
}
function dayFields(value: string, min: number, max: number): number[] | undefined {
  const entries = value.split(',').map(item => numberField(item, min, max));
  if (entries.some(item => item === undefined)) return undefined;
  return [...new Set(entries as number[])].sort((a, b) => a - b);
}

export function readBasicCron(raw: string): BasicCron | undefined {
  const fields = raw.trim().split(/\s+/);
  if (fields.length !== 5) return undefined;
  const [m, h, dom, month, dow] = fields as [string, string, string, string, string];
  const minute = numberField(m, 0, 59);
  if (minute === undefined || month !== '*') return undefined;
  const hour = numberField(h, 0, 23);
  if (dom === '*' && dow === '*') {
    if (h === '*') return { mode: 'hourly', minute, hour: 9, days: [] };
    if (hour !== undefined) return { mode: 'daily', minute, hour, days: [] };
  }
  if (hour === undefined) return undefined;
  const weekly = dom === '*' ? dayFields(dow, 0, 6) : undefined;
  if (weekly) return { mode: 'weekly', minute, hour, days: weekly };
  const monthly = dow === '*' ? dayFields(dom, 1, 31) : undefined;
  if (monthly) return { mode: 'monthly', minute, hour, days: monthly };
}
export function writeBasicCron(v: BasicCron): string {
  const days = [...new Set(v.days)].sort((a, b) => a - b).join(',');
  return [v.minute, v.mode === 'hourly' ? '*' : v.hour, v.mode === 'monthly' ? days : '*', '*', v.mode === 'weekly' ? days : '*'].join(' ');
}
export function cronClock(v: BasicCron) {
  return `${pad(v.hour)}:${pad(v.minute)}`;
}
export function describeCron(raw = ''): string {
  if (!raw.trim()) return t('triggers.cron.descEmpty');
  const v = readBasicCron(raw);
  if (v?.mode === 'hourly') return t('triggers.cron.descHourly', { minute: pad(v.minute) });
  if (v?.mode === 'daily') return t('triggers.cron.descDaily', { time: cronClock(v) });
  if (v?.mode === 'weekly') {
    const days = v.days
      .map((day, idx) => {
        const key = idx === 0 ? WEEKLY_LEAD_KEYS[day] : WEEKDAY_KEYS[day];
        return key ? t(key) : '';
      })
      .join(listSeparator());
    return t('triggers.cron.descWeekly', { days, time: cronClock(v) });
  }
  if (v?.mode === 'monthly') {
    return t('triggers.cron.descMonthly', { days: v.days.join(listSeparator()), time: cronClock(v) });
  }
  const fields = raw.trim().split(/\s+/);
  if (fields.length !== 5) return t('triggers.cron.descInvalidFields');
  const [minute, hour, day, month, weekday] = fields;
  if (hour === '*' && day === '*' && month === '*' && weekday === '*' && minute && /^\*\/(?:[2-9]|[1-5]\d)$/.test(minute)) {
    return t('triggers.cron.descEveryMinutes', { interval: minute.slice(2) });
  }
  const summary = ADVANCED_FIELD_KEYS
    .map((key, i) => `${t(key)} ${fields[i] === '*' ? t('triggers.cron.fieldAny') : (fields[i] ?? '')}`)
    .join(' · ');
  return t('triggers.cron.descAdvanced', { fields: summary });
}
