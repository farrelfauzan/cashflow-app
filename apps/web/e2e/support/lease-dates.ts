import { jakartaToday } from "../../src/lib/format/date";

// Start dates for the monthly leases that specs make, chosen so the invoices a lease has do not
// depend on today's date.
//
// The API makes an invoice 7 days before its due date (billing.LeadDays, decision 36). A lease
// that starts on the 1st therefore gets next month's invoice too during the last week of every
// month, so a spec that expects "last month and this month" or "one open invoice" breaks on
// those days. A lease that starts on today's day of the month has its next period about a month
// away: it never has an invoice for a period that has not started.
//
// Periods fall on the lease's start day, or on the last day of a month too short for it
// (CLAUDE.md "Billing and reminders"). The start day here is today's, clamped to last month's
// length, so every period below starts on or before the same day of its month as today.

function today(): { year: number; month: number; day: number } {
  const [year = 0, month = 1, day = 1] = jakartaToday(new Date())
    .split("-")
    .map(Number);
  return { year, month, day };
}

// Days in the month `offset` months from today's (0 = this month).
function daysInMonth(offset: number): number {
  const { year, month } = today();
  return new Date(Date.UTC(year, month + offset, 0)).getUTCDate();
}

// The day of the month a spec's monthly lease starts on: today's, or the last day of last
// month when last month is shorter.
function leaseDay(): number {
  return Math.min(today().day, daysInMonth(-1));
}

// The first day, YYYY-MM-DD, of the period `offset` months from the current one, for a monthly
// lease that starts on leaseDay(). leasePeriodStart(-1) is the start date of a lease that has
// last month's invoice (now debt) and this month's; leasePeriodStart(0) is the start of one
// that has only this month's; leasePeriodStart(1) is the next period, which no invoice has yet.
// Used as a start date with a negative offset, it gives a lease entered late with exactly
// -offset + 1 invoices: every period it has started on or before today.
export function leasePeriodStart(offset: number): string {
  const { year, month } = today();
  const day = Math.min(leaseDay(), daysInMonth(offset));
  return new Date(Date.UTC(year, month - 1 + offset, day))
    .toISOString()
    .slice(0, 10);
}
