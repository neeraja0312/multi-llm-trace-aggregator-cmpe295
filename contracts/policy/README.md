# Contract 8 — Policy document

Status: **v1, proposed** · Owner: Saransh (S4 Platform, block 2) · Changes need two approvals.

| File | What |
|---|---|
| [`policy.schema.json`](policy.schema.json) | JSON Schema of the document |
| [`example.yaml`](example.yaml) | A commented example. `policy` tests load it. |
| `policy/` (Go) | Parses, checks and applies it |
| `deploy/policy/default.yaml` | What the laptop profile and the dev cluster run |

One YAML file. A `default` policy, plus per-tenant policies under `tenants`.

## The three sections

| Section | What it does | Enforced by | When |
|---|---|---|---|
| `redaction` | Removes or replaces sensitive values | receiver | Before the span is written to the log |
| `sampling` | Keeps a share of traces | receiver | Before the span is written to the log |
| `retention` | How long spans live | processor stamps each row; ClickHouse TTL deletes | At write |

Everything is enforced **at ingest**. A value that was redacted never exists on our disks.

## Redaction

Per attribute, first rule that matches the key wins:

| Rule | Effect | Example |
|---|---|---|
| `drop_attributes` | The attribute is removed | `*.password` |
| `hash_attributes` | Value → `sha256:<16 hex>`. Stable, so you can still group by it. Salted with the tenant id. | `user.id` |
| `mask_attributes` | Value → `[REDACTED]` | `user.email` |

Keys are exact, or use `*` for any run of characters.

Then `patterns` are looked for inside every string value that is left, plus span names, event names and status messages.
A match becomes `[REDACTED:<name>]`.

| Pattern | Matches |
|---|---|
| `email` | email addresses |
| `credit_card` | 13–19 digits that pass the Luhn checksum (so order ids and timestamps are left alone) |
| `bearer_token` | `Bearer <token>` |
| `api_key` | `sk-…`, `pk-…`, `clew_…`, AWS `AKIA…`, GitHub `ghp_…` |
| `ssn` | `123-45-6789` |

`custom_patterns` are your own regexes. RE2 syntax, so a pattern can't be made to run forever. A pattern that matches the empty string is rejected.

Hashing is not anonymity: someone with a list of guesses can hash each one and compare.

## Sampling

`head_rate`: the share of traces kept. More than 0, at most 1.

- Decided from a hash of the trace id. Every receiver gives the same answer.
- A trace is kept or dropped **whole**.
- Dropped spans are not an error. The client gets a normal success.

Tail sampling (keep the errors, keep the slow ones) is 295B. It needs the processor.

## Retention

| Tier | Days |
|---|---|
| `short` | 7 |
| `standard` | 30 |
| `long` | 90 |

The processor writes `retention_days` on every row (contract 5, migration 0003). The table TTL uses it.

## How a tenant's policy is put together

- A section the tenant leaves out comes from `default`.
- A section the tenant sets **replaces** the default's section whole. No field-by-field merge.
  So one tenant block tells you everything about that section.

## Mistakes are errors

The file is checked when a service starts. The service refuses to start on:

- an unknown key (a typo like `drop_atributes` must not mean "redact nothing")
- an unknown pattern name, a bad regex, a rate outside (0, 1], an unknown tier

## Not in v1

- Policies come from a file (a ConfigMap in the cluster). The control plane does not serve them yet, so a change needs a restart.
- No tail sampling.
- No per-attribute rules for events only.
