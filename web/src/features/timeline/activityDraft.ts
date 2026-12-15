// An activity as the composer and the "schedule the next one" dialog hold it, and the API's fields made
// from it (docs/SPEC.md R-3.7.2): a day, or a day and a time of the reader's clock sent as an instant.
import type { Schemas } from '../../api/client';
import { isIsoDate } from '../records/CustomFieldInput';

export type ActivityFields = Schemas['ActivityFields'];

export interface ActivityDraft {
  type: string;
  subject: string;
  /** The day it is due, YYYY-MM-DD. */
  date: string;
  /** The time it is due on that day, HH:MM on the reader's clock; "" for the day only. */
  time: string;
  assigneeId: string | null;
  body: string;
}

/** A day as the API writes it, of a date's local calendar. */
export function isoDay(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${String(date.getFullYear()).padStart(4, '0')}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** A time of day typed as HH:MM, 00:00 to 23:59. */
export function isClockTime(text: string): boolean {
  return /^([01]\d|2[0-3]):[0-5]\d$/.test(text);
}

/** What is wrong with a draft's due day and time, or null. */
export function dueProblem(d: Pick<ActivityDraft, 'date' | 'time'>): 'date' | 'time' | null {
  if (!isIsoDate(d.date)) return 'date';
  if (d.time !== '' && !isClockTime(d.time)) return 'time';
  return null;
}

/** A new activity: a call, due today, assigned to whoever writes it. */
export function newActivity(assigneeId: string | null, type = 'call', today = new Date()): ActivityDraft {
  return { type, subject: '', date: isoDay(today), time: '', assigneeId, body: '' };
}

/**
 * The API's fields of a draft whose due day and time are valid: `dueDate` for a day, `dueAt` (the
 * instant the reader's clock shows then) for a day and time; exactly one of them.
 */
export function activityFields(d: ActivityDraft): ActivityFields {
  const due =
    d.time === '' ? { dueDate: d.date } : { dueAt: new Date(`${d.date}T${d.time}:00`).toISOString() };
  return {
    type: d.type,
    subject: d.subject.trim(),
    ...due,
    ...(d.assigneeId !== null && { assigneeId: d.assigneeId }),
    ...(d.body.trim() !== '' && { body: d.body }),
  };
}
