# Project tracker

`Clew Project Tracker.xlsx` tracks the original plan ("Building Clew") against what's done, for 295A and 295B. We share it with our advisor.

## Update it

1. Edit the status or notes in the PLAN DATA section of `build_tracker.py`.
2. Run `python docs/tracker/build_tracker.py` (needs `pip install openpyxl`).
3. Upload the new `.xlsx` to Drive. Open it with Google Sheets.

Don't change due dates or planned item text. Add a note instead.

## Tabs

| Tab | What it shows |
|---|---|
| Overview | What was due by today, and how much of it is done |
| Roadmap | Every planned item with due date, owner, status, Late / Due soon |
| Contracts | The 10 contracts and their freeze dates |
| Checkpoints | Go/no-go checks from the plan |
| Sprint Log / Matrix / Summary | Sprint-by-sprint work |
| Rotation | Who owns which subsystem each block |

## Still needs a team answer

- GCP credit balance confirmed in writing?

## Found on 2026-10-15

- CI ran for the first time on PR #1. All 5 test jobs pass after fixing the contracts job.
- `build-push` and `deploy-dev` haven't run yet. They need code on `main`, and the `GCP_PROJECT` repo variable is empty.
- Spans take about 14 s to reach ClickHouse locally. The December target is under 2 s.
