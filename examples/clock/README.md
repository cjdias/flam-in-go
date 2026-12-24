# clock, triggers and scheduler

Everything in flam that reads the time or waits goes through the
`flam.IClock` of the container (from the `clock` bundle). In a test you can
replace that clock with a fake one. Three features build on it:

- **triggers** (`trigger` bundle): pulse triggers call a callback once after
  a delay, recurring triggers call it every period, and cron triggers call it
  at the times matched by a cron expression. All of them run on their own
  goroutines and report failures to error handlers.
- **scheduler** (`scheduler` bundle): runs the `flam.IScheduledJob` values of
  the application on cron schedules set in the configuration. It supports
  timeouts, singleton jobs guarded by a lock, logging, and changing the
  schedules while the application runs. It is a process of the kennel of
  the `watchdog` bundle.

The clock and trigger bundles are core bundles: `app.New` registers them.

| Folder | What it shows | Needs |
|---|---|---|
| [clock](clock) | `IClock`: current time, parsing durations, times and locations, timers, tickers, `AfterFunc`, `After`; replacing the clock with a fixed fake through `Decorate` | nothing |
| [triggers](triggers) | pulse and recurring triggers, closing a trigger (also from its own callback), error handlers getting callback errors and panics, creation errors | nothing |
| [cron](cron) | cron triggers with a seconds field, time zones (`Location`, `CRON_TZ=`), `Next`, `Schedule`, `ValidateCron` | nothing |
| [scheduler](scheduler) | scheduled jobs from the configuration: timeout (`context.Cause` is `ErrTimeout`), a singleton job skipped while another holder has its memory lock, an inactive job, the scheduler's log entries, stopping the run by closing the kennel | nothing |
| [scheduler_dynamic](scheduler_dynamic) | `IScheduler` while running: `Jobs`, `Schedule`, `Next`, `Reschedule` (an invalid schedule is refused), pausing and resuming with `SetActive`, reconfiguring a job through `IConfig.Set` when `observe` is on | nothing |
