# Recurrence formats and business calendars for Temporal

**Recommendation.** Start with a versioned iCalendar recurrence subset for interoperability. For banks, prioritize a separate business-date operation that can move a payment to an eligible date and explain why. For enterprise migrations, explore Control-M and Oracle Scheduler imports. These are proposals. The current Go and Rust parsers accept the [Temporal contract](../CLIENTS.md).

## Why the order of operations matters

Take May 2026, with Saturday and Sunday closed, Friday May 29 declared a synthetic holiday and Monday June 1 open. Four similar instructions produce four different results.

| Instruction | Result | Reason |
| --- | --- | --- |
| Last weekday | Fri May 29 | Monday through Friday ignores the holiday |
| Last weekday, then remove May 29 with iCalendar EXDATE | No May occurrence | Removing an occurrence does not select a replacement |
| Last open day, or month-end with Modified Following | Thu May 28 | Moving Sun May 31 forward crosses into June, so roll back |
| Month-end with Following | Mon June 1 | Crossing the month boundary is allowed |

This example should become a shared Go and Rust test. [RFC 5545](https://www.rfc-editor.org/rfc/rfc5545.html#section-3.8.5.3) applies exclusions to the recurrence set. [Oracle DBMS_SCHEDULER](https://docs.oracle.com/en/database/oracle/oracle-database/26/arpls/DBMS_SCHEDULER.html) evaluates named schedule exclusions before positional selection. [OpenGamma Strata](https://strata.opengamma.io/apidocs/com/opengamma/strata/basics/date/BusinessDayConventions.html) specifies how each business-day adjustment moves a date.

## What banks would actually import

| Customer and job | Source | Integration boundary |
| --- | --- | --- |
| Retail banking, recurring transfers | [UK Open Banking standing-order frequencies](https://openbankinguk.github.io/knowledge-base-pub/standards/read-write.html) | Import frequency, anchor, limits and point in time. `MNTH` with `PointInTime=-1` means month-end. `WODL` needs an agreed working calendar. Treat v3 patterns such as `IntrvlMnthDay:01:-1` as legacy reads only. |
| Treasury, cash movement | [ISO 20022 as used by ECB TARGET, §3.1.1.3](https://www.ecb.europa.eu/paym/target/coco/shared/docs/CRDM_UDFS_R2026.JUN_clean_20260119.en.pdf#page=319) | A specific message profile can supply order details. For instance, `camt.070` returns standing-order information. Parse the agreed profile before schedule evaluation. Require execution rules separately if the message lacks them. |
| Derivatives, coupon resets and payments | [FpML calculation period frequency](https://www.fpml.org/spec/fpml-5-12-4-rec-1/html/reporting/schemaDocumentation/schemas/fpml-shared-5-12_xsd/complexTypes/CalculationPeriodFrequency.html) and [FINOS Common Domain Model](https://cdm.finos.org/docs/product-model/) | Extract the selected event stream. Model period boundaries, roll convention, irregular first or last periods (stubs), center calendars, date adjustment and lag. Preserve calculation, reset and payment dates separately. |
| Lending, projected contract events | [ACTUS technical specification](https://www.actusfrf.org/techspecs) | Let a contract engine compute the obligations. Import dated events with stable IDs and revisions. Keep cash-flow calculations and changing contract state in the application. |
| Bank operations, clearing deadlines | [FedACH processing schedule](https://www.frbservices.org/resources/resource-centers/same-day-ach-resource-center/fedach-processing-schedule/) | Keep transmission, distribution and settlement windows distinct. A cutoff needs time-of-day data and an explicit missed-window policy. A holiday list alone is insufficient. |

For a first financial API, support unadjusted, Following, Preceding, Modified Following and Modified Preceding with a versioned calendar. Generate unadjusted dates from the original anchor each time so dates cannot drift. Roll the selected date, then apply any specified lag in its own calendar and resolve the local execution time. Require explicit ordering for contracts with different conventions. Use [Strata PeriodicSchedule](https://strata.opengamma.io/schedules/) as an independent test oracle on matching conventions. Keep day-count fractions and monetary amounts outside the scheduling engine.

## Other useful imports

| Source | Users | Initial scope and limits |
| --- | --- | --- |
| [iCalendar RFC 5545](https://www.rfc-editor.org/rfc/rfc5545.html#section-3.3.10), [Google Calendar](https://developers.google.com/workspace/calendar/api/concepts/events-calendars) | Booking, billing, workforce scheduling | Begin with one anchored rule, UTC or named zone, explicit inclusion and exclusion dates. Compare equivalent instance lists against Google Calendar. Treat event overrides and multiple rules as separate capabilities. |
| [Quartz CronTrigger](https://www.quartz-scheduler.org/documentation/quartz-2.3.0/tutorials/crontrigger.html) | JVM batch jobs | Explicit dialect tag for weekday numbering, `?`, `L`, `W` and `#`. Nearest weekday has no built-in holiday awareness. |
| [Control-M rule-based calendars](https://documents.bmc.com/supportu/controlm-saas/en-US/Documentation/Job_scheduling.htm) and Oracle Scheduler | Bank batch operations, enterprise data pipelines | Resolve named calendars from a supplied snapshot. Capture whether a shift precedes confirmation or follows it. Keep job dependencies and run conditions in workflows. |
| [GTFS Schedule](https://gtfs.org/documentation/schedule/reference/) | Public transit | Combine service weekdays with added and removed dates. Preserve the service date for times past midnight such as `24:55:00`. |
| [FHIR R5 Timing](https://hl7.org/fhir/R5/datatypes-definitions.html#Timing) | Healthcare operations | Import deterministic clock times with explicit zone and bounds. Event-relative instructions need a workflow signal or source event. Reject underspecified times. |

## Candidate iCalendar contract

The following recurrence fragment selects the final weekday of each month at 09:00 New York time, then removes the May occurrence.

```ical
DTSTART;TZID=America/New_York:20260430T090000
RRULE:FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1
EXDATE;TZID=America/New_York:20260529T090000
```

- Preserve the submitted fragment byte for byte. Require a matching start and reject ambiguous floating times, unknown extensions and unsupported zone definitions explicitly. Keep the profile name and version with the source.
- Compile simple UTC weekday masks into existing calendar predicates when the anchor, bounds and result set match. Evaluate month-relative positions in their own frequency period. An anchored every-other-week rule needs its week start and phase. A fixed 14-day duration in UTC can change local clock time at DST.
- Count from the original start even when seeking far ahead. A matching start counts toward `COUNT`. Reject simultaneous `COUNT` and `UNTIL`. Apply the inclusive end bound with the correct value type. Union explicit dates and remove exclusions after rule expansion.
- Test [explicit local timestamps](https://www.rfc-editor.org/rfc/rfc5545.html#section-3.3.5) separately from generated instances. Select the first copy of a repeated local time for this profile. Skip generated invalid dates and missing local times without spending a count. Existing Temporal calendars can emit both copies of a fold. Preserve their behavior.

## Evaluation and verification

Keep the existing simple-spec path unchanged. Dispatch once at compile time. Share immutable calendar data by ID and revision with explicit coverage dates and open-day overrides. Load it outside next-time evaluation. Reject missing coverage distinctly from exhaustion. A rule that moves dates backward or forward needs a conservative search window around the cursor. For example, seeking after Sunday must still find a Saturday obligation rolled to Monday.

Do not silently coalesce distinct financial obligations adjusted to the same instant. Preserve the original obligation date, adjusted date and resulting instant for audit. Keep jitter disabled by default for deadline-bound instructions.

Before enabling a profile, compare each engine to independently derived expected dates, including the example above, leap days, DST, calendar revision changes, two obligations rolling to Monday and coverage exhaustion. In Quint, enumerate short calendars with arbitrary closed days and prove that each adjustment selects the nearest permitted date in the requested direction, respects modified month boundaries and preserves obligation IDs. Measure single-result latency and retained bytes with shared calendars before optimizing long previews.
