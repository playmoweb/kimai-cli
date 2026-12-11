# Kimai CLI

Track time, review your week, and manage projects, deadlines and budgets from the terminal. Kimai CLI is an independent, open-source client for the [Kimai REST API](https://www.kimai.org/documentation/rest-api.html).

```sh
kimai status
kimai today
kimai projects
kimai report --period week --group-by project,activity
kimai budget "Website redesign"
```

Timers, time entries, and reports are personal by default. Use `report --all-users` for team hours or `budget` for a project's balance, subject to your Kimai permissions. Commands and flags are in English. Interactive prompts, help, and human-readable output are currently in French.

[Install](#install) · [Connect](#connect-to-kimai) · [Projects](#check-project-dates) · [Track time](#track-time) · [Reports](#review-and-export-time) · [Budgets](#check-a-project-budget) · [Automation](#use-kimai-in-scripts) · [Agent skill](#use-the-agent-skill)

## Install

### Install the CLI and the skill for Codex and Claude Code

Run one command for your platform. The installer downloads the latest stable [GitHub release](https://github.com/playmoweb/kimai-cli/releases/latest) for your CPU, verifies the archive's SHA-256 checksum, and installs the CLI and both copies of the skill. You don't need Go or administrator privileges.

**Linux and macOS** · [Review install.sh](install.sh)

```sh
curl -fsSL https://raw.githubusercontent.com/playmoweb/kimai-cli/main/install.sh | sh
```

**Windows PowerShell** · [Review install.ps1](install.ps1)

```powershell
irm https://raw.githubusercontent.com/playmoweb/kimai-cli/main/install.ps1 | iex
```

The CLI goes in `~/.local/bin`. If that directory is missing from your `PATH`, add `export PATH="$HOME/.local/bin:$PATH"` to your shell profile on Linux or macOS. On Windows, add `%USERPROFILE%\.local\bin` to your user `Path`. Open a new terminal, run `kimai --version`, then [connect to Kimai](#connect-to-kimai) and start a new agent session.

Run the same command to update. It replaces the executable and the two [skill files](#use-the-agent-skill). Back up any local edits first. Your credentials, project settings, and shell profile stay untouched.

### Install the CLI with Go

With Go 1.26 or later, install the latest tagged release from GitHub.

```sh
go install github.com/playmoweb/kimai-cli/cmd/kimai@latest
```

### Build from source

From the repository root, use Go 1.26 or later. CI uses Go 1.26.11.

```sh
go install ./cmd/kimai
kimai --version
```

Make sure your Go binary directory is on your `PATH`. To run directly from the checkout, build with `go build -o bin/kimai ./cmd/kimai` and use `./bin/kimai` in the examples. On Windows, use `go build -o bin/kimai.exe ./cmd/kimai` and run `.\bin\kimai.exe`.

### Use a release archive

Download an archive and `checksums.txt` from [GitHub Releases](https://github.com/playmoweb/kimai-cli/releases/latest). Each release archive contains a standalone executable, documentation, license notices, and the [agent skill](skills/kimai/SKILL.md). Choose the file for your operating system and CPU.

| Platform | Intel or AMD 64-bit | ARM64 |
| --- | --- | --- |
| Linux | `linux_amd64.tar.gz` | `linux_arm64.tar.gz` |
| macOS | `darwin_amd64.tar.gz` | `darwin_arm64.tar.gz` (Apple silicon) |
| Windows | `windows_amd64.zip` | `windows_arm64.zip` |

Compare the archive's SHA-256 digest with its entry in `checksums.txt`. Use `sha256sum` on Linux, `shasum -a 256` on macOS, or `Get-FileHash -Algorithm SHA256` in PowerShell. Extract the archive and place `kimai` or `kimai.exe` in a directory on your `PATH`.

## Connect to Kimai

Create a personal API token in your Kimai profile. Replace the example URL with your instance's HTTPS address, including any installation subdirectory.

```sh
kimai auth login --url https://kimai.example.com
kimai auth status
kimai today
```

Enter the token at the hidden prompt. The CLI verifies your identity before saving the token in the system keyring. Linux requires a D-Bus session with Secret Service. Only the instance URL is saved in `kimai/connection.json` under your OS user configuration directory. The client does not follow HTTP redirects.

- **For automation or a machine without a keyring**, supply both `KIMAI_URL` and `KIMAI_TOKEN` through the process environment using your secret manager. The pair takes precedence over saved credentials and is never persisted. Unset both variables before running `auth login`.
- **To disconnect**, run `kimai auth logout`. This removes the saved local connection. Revoke the token in Kimai if needed. Environment variables remain under the control of the calling process.

Keep tokens out of command arguments, configuration files, shell history, and issue reports. Your instance's API reference is available at `/api/doc`.

## Check project dates

```sh
kimai projects
kimai projects --all --json
kimai projects Atlas
kimai projects 42 --json
```

`projects` lists visible projects, including future projects, projects past their end date, and projects with no time entries. Add `--all` to include hidden projects you can access. Pass an exact name or ID to inspect one project. You can check dates without budget access.

The countdown uses calendar days from today in your Kimai account's time zone, even in historical reports. For example, on December 9, 2026, a November 30 deadline appears as **Dépassée de 9 j**. A past deadline alone does not mean the project is closed.

With `--json`, `data` is an array for the list and an object for one project. Each project includes its ID, name, customer, visibility and three date fields.

| Field | Meaning |
| --- | --- |
| `project_start`, `project_end` | Calendar dates in `YYYY-MM-DD` format |
| `project_days_remaining` | Positive before the deadline, zero on the day, negative afterward |

An unset date appears as `—` in text, `null` in JSON and an empty cell in report CSV. An unset end date also leaves the countdown empty. If the CLI cannot read a date, it shows `Indisponible` and identifies the project in a warning.

## Manage projects

Create a project with its name and a customer name or ID. Kimai supplies defaults for omitted fields. To change an existing project, pass its exact name, ID, or `--current` to select the project configured in the Git repository. This also works for expired and hidden projects.

```sh
kimai project create Atlas --client Acme --start 2027-01-01 --time-budget 40h
kimai project edit 42 --end 2027-03-31 --time-budget 80h
kimai project edit --current --clear-end
kimai project edit Atlas --visible=false
kimai project edit 42 --visible=true
```

`edit` sends only the fields you specify. Use calendar dates (`YYYY-MM-DD`) with `--start`, `--end`, `--order-date` and `--locked-until`. Each has a corresponding edit option such as `--clear-start` to remove its value. Use `--visible=false` to deactivate a project and preserve its time entries.

| What to change | Options |
| --- | --- |
| Project details | `--name` on edit, `--client`, `--number`, `--description`, `--color` from the instance palette |
| Billing and ordering | `--billable`, `--invoice-text`, `--order-number`, `--order-date` |
| Budgets | `--budget` in the customer's currency, `--time-budget 12h30`, `--budget-type month` or `--budget-type all` |
| Activities and access | `--global-activities`, `--locked-until`, `--visible`, repeatable `--team ID` on creation |

Use the following commands with the same project selector. IDs in the examples stand for records in your own instance.

| Action | Example |
| --- | --- |
| List, add or remove a rate | `kimai project rate list 42` · `kimai project rate add 42 --rate 90 --internal-rate 45` · `kimai project rate remove 42 --rate-id 12 --yes` |
| Set a user-specific fixed rate | `kimai project rate add 42 --rate 350 --fixed --user 7` |
| Read or update configured custom fields | `kimai project meta list 42` · `kimai project meta set 42 --name reference --value A-24` |
| Read or add comments | `kimai project comment list 42` · `kimai project comment add 42 --message "Ready for review"` |
| Pin, unpin or delete a comment | `kimai project comment pin 42 --comment 15` · `kimai project comment unpin 42 --comment 15` · `kimai project comment delete 42 --comment 15 --yes` |
| Assign or remove a team | `kimai project team add 42 --team 8` · `kimai project team remove 42 --team 8 --yes` |

These commands were tested against Kimai 2.74.0. Available fields depend on the instance version, configuration and account permissions. Project creation and editing return the saved Kimai project in JSON. If the server omits the invoice label after an update, read `data.warning`. For a hidden custom field, a successful update returns `value_returned: false`. Use `kimai project edit --help --agent` for the full option list.

## Track time

Replace `Atlas`, `Dev`, and the numeric IDs below with values from your instance. Use an exact name (case-insensitive) or an ID. If a name matches multiple projects, the interactive selector shows the customer, ID, project dates and countdown. Use the arrow keys and Enter to choose, or Escape to cancel. Activities are checked against the selected project.

### Start and stop timers

```sh
kimai start Atlas --activity Dev --description "Review the sign-in flow"
kimai status
kimai stop
```

If a timer is running, `start` asks for confirmation. Depending on your Kimai settings, starting a new timer may stop the previous one. Check `status` for the resulting list.

With multiple timers, `stop` prompts you to choose one. Use `kimai stop 142` to target a specific timer or `kimai stop --all` to confirm stopping all your active timers.

### Log completed work

Choose **one** of these alternatives to record 90 minutes yesterday. The third uses the fixed start time configured in Kimai. If the instance has no fixed start time, supply `--from`.

```sh
kimai add Atlas --activity Dev --date yesterday --from 09:00 --to 10:30
kimai add Atlas --activity Dev --date yesterday --from 09:00 --duration 90m
kimai add Atlas --activity Dev --date yesterday --duration 1h30
```

Dates use your account's time zone. `--date` accepts `today` (the default), `yesterday`, or `YYYY-MM-DD`. An end time earlier than the start falls on the following day. The CLI rejects ambiguous or nonexistent local times during daylight saving transitions.

Project selection uses the day the entry starts. Both project dates are inclusive, and an unset date leaves that side open. For example, you can log work for November 30 on a visible project that ended that day, even if you enter it in December. Changing only an entry's date keeps its project and lets Kimai validate the change.

### Correct an entry

```sh
kimai list --period yesterday
kimai edit 142 --description "Review the sign-in fix" --duration 1h45
kimai delete 143
```

`edit` preserves omitted fields. `add`, `start`, and `edit` accept `--description`, `--tags backend,bugfix`, and `--billable` or `--billable=false`. Tags must exist in Kimai. On edit, `--tags` replaces the entire list and `--tags ""` clears it. The CLI checks ownership before editing or deleting an entry. Deletion requires confirmation.

### Set project defaults in a Git repository

```sh
kimai config project Atlas --activity Dev
kimai config show
```

This writes the resolved IDs to `.kimai/config.json` at the repository root. The activity is optional.

```json
{"project":42,"activity":12}
```

From any subdirectory, `kimai start` and `kimai add` use those defaults. `kimai budget` uses only the project. Explicit arguments take precedence. Project management commands use the configured ID when you pass `--current`. Share this file only with people using the same instance and IDs. It cannot change the server or credentials.

## Review and export time

```sh
kimai today
kimai week
kimai month
kimai list --from 2026-03-01 --to 2026-03-15 --client Acme --project Atlas --tag backend
kimai report --period last-week --group-by day,project,activity
kimai report --period month --group-by client,project,billable --csv > hours.csv
```

- `list` defaults to your full history. `report` defaults to the current month grouped by project. Choose inclusive `--from` and/or `--to` dates, or use `--period` with `today`, `yesterday`, `week`, `last-week`, `month`, or `last-month`. Weeks start on Monday.
- All five commands support `--client`, `--project`, `--activity`, and `--tag`. Filters combine. A tag list such as `--tag backend,bugfix` matches entries with either tag.
- Reports use completed durations and rounding from Kimai. An entry from Sunday 23:00 to Monday 01:00 counts as two hours on Sunday. `today`, `week`, and `month` show running timers separately. `list` includes running timers that started in the selected period.

Combine `day`, `week`, `month`, `client`, `project`, `activity`, `tag`, and `billable` in `--group-by`. Each row includes the entry count, duration, average, share of total time, billable and non-billable time, and billable percentage. Unavailable metrics are `null` in JSON.

When grouping by tag, an entry with two tags contributes to both rows and only once to the overall total. Use `report_duration_seconds` in the personal CSV for that total. CSV export writes locally and leaves the Kimai export flag unchanged.

### Read project dates in reports

`week`, `month` and personal or team reports grouped by `project` include the [project date fields](#check-project-dates) on each group row. In JSON, read `data.rows` for `report` and `data.report.rows` for `week` and `month`. The weekly breakdown in `data.daily` includes the same fields.

If dates are unavailable, the report keeps the hours and totals. Check `data.project_dates_warning` for personal reports, `data.report.project_dates_warning` for `week` and `month`, or `data.warning` for team reports.

Only `report` supports `--csv`. When grouped by project, it appends the three date fields in the order shown above. Personal CSV adds a final `project_dates_warning` column, populated only on affected rows. Team CSV uses the existing `warning` field on the total row and leaves date cells empty on total and active rows. Existing column positions stay the same. Update readers that expect a fixed column count.

### Report team hours across projects

```sh
kimai report --period week --all-users --group-by user,client,project
kimai report --period week --all-users --json
kimai report --from 2026-03-01 --to 2026-03-15 --all-users --csv > team.csv
```

`--all-users` is available only on `report`. It covers matching entries across accessible projects, even in a repository with a default project. It defaults to `user,client,project` and accepts the same date, client, project, activity and tag filters as a personal report. Grouping by `user` requires `--all-users`. IDs distinguish people with identical names. Dates use the signed-in account's time zone.

The CLI reads [all pages](https://www.kimai.org/documentation/api-pagination.html) of [`GET /api/timesheets?user=all&full=1`](https://github.com/kimai/kimai/blob/0d6c7a38d53b98bea4bcf61ce47d2335ab40ba9b/src/API/TimesheetController.php#L111-L166) using your existing credentials. **Check the visibility warning before sharing totals.** Kimai can silently limit results to your entries without `view_other_timesheet`. Even when colleagues appear, team and project permissions may hide other entries. A refusal (HTTP 403) stops the report with exit code 4. A failed page produces no partial report.

Only completed entries contribute to the total and its billable and non-billable breakdown. Running timers started in the selected period appear separately.

When grouping by `project`, **Budget utilisé** shows the percentage of each project's time budget consumed by completed billable work across the visible team. It uses the same period as `kimai budget` (current month for monthly budgets, full history otherwise), even for a weekly or filtered report. The same percentage appears on every row for that project. It can exceed 100%. Never add these percentages together.

The CLI checks each distinct project's budget once and reads its usage only when a positive time budget is visible. An unset or inaccessible budget appears as `—` in text, `null` in JSON and an empty cell in CSV. The warning identifies inaccessible projects. JSON and CSV use `budget_used_percent` on group rows. JSON also includes `budget_period` (`all` or `YYYY-MM`) when available.

- JSON keeps `data.rows` and `data.total` and adds `data.scope` (`all_visible_users`), `data.warning` and `data.active`. Each timer includes its ID, user, project, start time and elapsed seconds.
- CSV uses `row_type` to distinguish `group`, `total` and `active`. Read the `total` row for the overall metrics and `warning`, even on an empty report. Timers use `elapsed_seconds` and leave completed durations blank.

## Check a project budget

```sh
kimai budget Atlas
kimai budget --project 42 --json
kimai budget
```

The command sums completed entries across all activities and people visible to you. Only billable time consumes the project's time budget. A monthly budget covers the current calendar month in your account's time zone. Other budgets cover the project's full history.

For example, if a team logs 10 h 30 min against a 40-hour budget and one hour is non-billable, the team has consumed **9 h 30 min** and has **30 h 30 min left**.

| JSON field in `data` | Meaning |
| --- | --- |
| `budget_seconds` | Configured time allowance |
| `consumed_seconds`, `consumed_percent` | Billable time and percentage used |
| `remaining_seconds`, `overrun_seconds` | Remaining time, floored at zero, and any excess |
| `total_seconds`, `non_billable_seconds` | All completed time and its non-billable portion |
| `period` | `all` or the current month as `YYYY-MM` |
| `project_start`, `project_end`, `project_days_remaining` | [Project dates and countdown](#check-project-dates), independent of the budget period |
| `warning` | Project dates are unavailable or no other contributor's entries were visible. In the latter case, check `view_other_timesheet` before relying on the balance. |

If no time budget is set, the allowance, remaining time, overrun, and percentage are `null`. A hidden budget returns an error. The output contains no individual timesheets.

## Use Kimai in scripts

Commands print text in a terminal and JSON when standard output is redirected. Use `--plain` to force text, `--json` for a single JSON document without prompts, or `report --csv` for UTF-8 CSV. Text errors go to standard error. Regular help and `--version` use text.

```sh
kimai commands --json
kimai projects --help --agent
kimai add --help --agent
kimai status --json | jq -e 'if .ok then .data | length else error(.error) end'
kimai report --period week --json | jq -e '.data.total.duration_seconds'
```

The last two examples use `jq`. An empty `status` or `list` result is `{"ok":true,"data":[]}`. Durations are in seconds and timestamps include a UTC offset. Errors include `ok: false`, `code`, `error`, and `retryable`, with optional `hint` and `data`.

| Exit code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Network, server validation, or other error |
| 2 | Invalid input, configuration, selection, or confirmation |
| 3 | Authentication failed |
| 4 | Permission denied |
| 5 | Conflict or unconfirmed write |
| 6 | Some timers failed to stop |

Without a terminal, deletion, stopping all timers, and starting with an active timer require `--yes`. This flag cannot resolve an ambiguous name or choose a timer.

**Check before retrying a write.** Kimai may have saved the change after `creation_unconfirmed`, `write_unconfirmed`, `write_mismatch`, or `refresh_failed`. For time entries, inspect `list` and `status`. For projects, check `projects --all`, the relevant rate, comment or metadata list, or the team assignment in Kimai. After `partial_failure`, inspect each ID in `data` and retry only confirmed failures.

## Use the agent skill

The [one-line installer](#install) sets up both agents. If you installed the CLI manually, copy the [skill directory](skills/kimai) from the repository or release archive to the location for each agent you use. Keep the filename `SKILL.md` and make sure `kimai` is on the agent's `PATH`.

| Client | Destination |
| --- | --- |
| Codex | `~/.agents/skills/kimai/` |
| Claude Code | `~/.claude/skills/kimai/` |

Open a new session and try “Use Kimai to summarize my hours this week by project.” The skill can carry out precise time-entry requests. It asks for approval before recording estimates inferred from Git history or deleting entries.

## Contributing and security

See [Contributing](CONTRIBUTING.md) for the development setup, tests, and release checks. Follow the [security policy](SECURITY.md) to report a vulnerability privately.

## License

Kimai CLI is distributed under the [MIT License](LICENSE). Binary distributions include [third-party license notices](THIRD_PARTY_NOTICES.md).
