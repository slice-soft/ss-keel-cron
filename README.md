<img src="https://cdn.slicesoft.dev/boat.svg" width="400" />

# ss-keel-cron
Official cron addon for Keel — scheduled jobs with cron expressions, implements contracts.Scheduler.

[![CI](https://github.com/slice-soft/ss-keel-cron/actions/workflows/ci.yml/badge.svg)](https://github.com/slice-soft/ss-keel-cron/actions)
[![Release](https://img.shields.io/github/v/release/slice-soft/ss-keel-cron)](https://github.com/slice-soft/ss-keel-cron/releases)
![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)
[![Go Report Card](https://goreportcard.com/badge/github.com/slice-soft/ss-keel-cron)](https://goreportcard.com/report/github.com/slice-soft/ss-keel-cron)
[![Go Reference](https://pkg.go.dev/badge/github.com/slice-soft/ss-keel-cron.svg)](https://pkg.go.dev/github.com/slice-soft/ss-keel-cron)
![License](https://img.shields.io/badge/License-MIT-green)
![Made in Colombia](https://img.shields.io/badge/Made%20in-Colombia-FCD116?labelColor=003893)


## Scheduled jobs for Keel

`ss-keel-cron` runs background jobs on a cron schedule in a [Keel](https://keel-go.dev) project, using the expression parser and runner of [robfig/cron v3](https://github.com/robfig/cron).
It implements `contracts.Scheduler` from `ss-keel-core`, so `app.RegisterScheduler` starts it when the app listens and stops it on shutdown.

---

## 🚀 Installation

```bash
keel add cron
```

The Keel CLI will:
1. Add `github.com/slice-soft/ss-keel-cron` as a dependency.
2. Create `cmd/setup_cron.go` and inject `cronScheduler := setupCron(app, appLogger)` into `cmd/main.go`.
3. Add `cron.*` properties to `application.properties` and `CRON_*` examples to `.env` and `.env.example`.

---

## ⚙️ Configuration

| Property | Env var | Default | |
|---|---|---|---|
| `cron.enabled` | `CRON_ENABLED` | `true` | Run jobs on this instance |
| `cron.timezone` | `CRON_TIMEZONE` | UTC | IANA zone the expressions use (`America/Bogota`) |
| `cron.seconds` | `CRON_SECONDS` | `false` | Six-field expressions with a leading seconds field |
| `cron.shutdown-timeout` | `CRON_SHUTDOWN_TIMEOUT` | `5s` | How long shutdown waits for running jobs |
| `cron.disable-tracing` | — | `false` | No OpenTelemetry span per run |

In code:

```go
scheduler, err := sscron.New(sscron.Config{
    Enabled:  true,
    Timezone: "America/Bogota",
    Logger:   appLogger,
    OnError: func(job string, err error) {
        alerts.Notify("job %s failed: %v", job, err)
    },
})
app.RegisterScheduler(scheduler)
```

`New` fails only on an unknown time zone.

---

## ⏱️ Jobs

```go
err := cronScheduler.Add(contracts.Job{
    Name:     "cleanup-expired-sessions",
    Schedule: "0 * * * *", // every hour
    Handler: func(ctx context.Context) error {
        return sessions.DeleteExpired(ctx)
    },
})
```

`Add` returns an error for an empty or repeated name, a nil handler or an invalid expression, so a typo fails at startup instead of never running. Jobs added after the scheduler started are scheduled right away.

| Expression | Meaning |
|---|---|
| `*/15 * * * *` | Every 15 minutes |
| `0 9 * * 1-5` | Weekdays at 9:00 |
| `0 0 1 * *` | First day of each month |
| `@hourly`, `@daily`, `@weekly` | Descriptors |
| `@every 30s` | Fixed interval |
| `*/10 * * * * *` | Every 10 seconds (`cron.seconds=true`) |

Each run:

- gets a context that is cancelled when shutdown runs out of time;
- is **skipped** if the previous run of the same job is still going, never stacked;
- recovers a panic and reports it as a failed run;
- logs a failure with `Warn` and calls `Config.OnError`.

`Run(ctx, name)` runs a job now, in the caller's goroutine, with the same guarantees; `Jobs()` returns each job's next run, run and failure counts, last duration and last error.

---

## 🛑 Shutdown

`app.RegisterScheduler` registers `Stop` as a shutdown hook. On SIGINT/SIGTERM no new run starts; running jobs get `cron.shutdown-timeout` (5 s) to finish, then their context is cancelled and they get one more second to return. The cap leaves the rest of core's 10 s shutdown deadline to the hooks that run after it, such as the OpenTelemetry flush.

---

## 🧭 Several replicas

Every instance runs every job. With more than one replica, set `CRON_ENABLED=false` on all but one (a dedicated worker service works well), or make the jobs idempotent.

---

## 🔭 Tracing and DevPanel

Each run records an OpenTelemetry span `cron <name>` with `cron.job.name`, `cron.job.schedule` and `cron.job.trigger` (`schedule` or `manual`). Database and HTTP calls made with the job's `ctx` nest under it. Spans go to the global tracer provider, so they appear when `ss-keel-otel` is enabled and cost nothing otherwise.

With DevPanel installed, `keel add` writes `cronScheduler.RegisterWithPanel(panel)`: every run, failure and skipped run shows up in the Addons tab.

---

## 🤚 CI/CD and releases

- **CI** runs on every pull request targeting `main` via `.github/workflows/ci.yml`.
- **Releases** are created automatically on merge to `main` via `.github/workflows/release.yml` using Release Please.

---

## 💡 Recommendations

* Keep handlers idempotent: a deploy, a restart or a second replica can repeat a run.
* Pass the job's `ctx` to every database and HTTP call, so shutdown can cancel them and their spans nest under the run.
* Set `CRON_TIMEZONE` explicitly when a schedule means a local hour ("9:00 in Bogotá"); the default is UTC.

---

## Contributing

See [CONTRIBUTING.md](./CONTRIBUTING.md) for setup and repository-specific rules.
The base workflow, commit conventions, and community standards live in [ss-community](https://github.com/slice-soft/ss-community/blob/main/CONTRIBUTING.md).

## Community

- 💬 **Questions and chat:** [SliceSoft Discord](https://discord.gg/JTTXyX5cEQ), channel `#help`
- 🐛 **Bugs, ideas and proposals:** [open an issue](https://github.com/slice-soft/ss-keel-cron/issues/new/choose)
- 📜 **Governance:** the rules for every SliceSoft project live in [ss-community](https://github.com/slice-soft/ss-community). Key documents:

| Document | |
|---|---|
| [CONTRIBUTING.md](https://github.com/slice-soft/ss-community/blob/main/CONTRIBUTING.md) | Workflow, commit conventions, and PR guidelines |
| [GOVERNANCE.md](https://github.com/slice-soft/ss-community/blob/main/GOVERNANCE.md) | Decision-making, roles, and release process |
| [CODE_OF_CONDUCT.md](https://github.com/slice-soft/ss-community/blob/main/CODE_OF_CONDUCT.md) | Community standards |
| [VERSIONING.md](https://github.com/slice-soft/ss-community/blob/main/VERSIONING.md) | SemVer policy and breaking changes |
| [SECURITY.md](https://github.com/slice-soft/ss-community/blob/main/SECURITY.md) | How to report vulnerabilities |
| [MAINTAINERS.md](https://github.com/slice-soft/ss-community/blob/main/MAINTAINERS.md) | Active maintainers |

## License

MIT License - see [LICENSE](LICENSE) for details.

## Links

- Website: [keel-go.dev](https://keel-go.dev)
- GitHub: [github.com/slice-soft/ss-keel-cron](https://github.com/slice-soft/ss-keel-cron)
- Documentation: [docs.keel-go.dev](https://docs.keel-go.dev)

---

Made by [SliceSoft](https://slicesoft.dev) — Colombia 💙
