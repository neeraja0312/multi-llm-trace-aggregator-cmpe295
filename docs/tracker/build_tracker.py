"""Builds docs/tracker/Clew Project Tracker.xlsx.

Edit the data in the PLAN DATA section (statuses, notes), then run:
    pip install openpyxl
    python docs/tracker/build_tracker.py
Upload the .xlsx to Google Drive and open it with Google Sheets.
"""
import os
# ---------- PLAN DATA (from "Building Clew") ----------
import datetime as dt
D=dt.date
# rotation: block -> subsystem -> owner
ROT = {
 "B1": {"S1 Surface":"Saransh","S2 Data":"Neeraja","S3 Engine":"Vandan","S4 Platform":"Kavan"},
 "B2": {"S1 Surface":"Vandan","S2 Data":"Kavan","S3 Engine":"Neeraja","S4 Platform":"Saransh"},
 "B3": {"S1 Surface":"Neeraja","S2 Data":"Saransh","S3 Engine":"Kavan","S4 Platform":"Vandan"},
 "B4": {"S1 Surface":"Kavan","S2 Data":"Vandan","S3 Engine":"Saransh","S4 Platform":"Neeraja"},
}
MONTHS = {  # month: (course, label, due, block)
 "M1":("295A","M1 · Sep · Foundation",D(2026,9,30),"B1"),
 "M2":("295A","M2 · Oct · Core subsystems",D(2026,10,31),"B1"),
 "M3":("295A","M3 · Nov · Thicken the pipe",D(2026,11,30),"B2"),
 "M4":("295A","M4 · Dec · 295A gate",D(2026,12,15),"B2"),
 "Bridge":("Bridge","Bridge · Jan",D(2027,1,31),None),
 "M5":("295B","M5 · Feb · Advanced",D(2027,2,28),"B3"),
 "M6":("295B","M6 · Mar · Scale & harden",D(2027,3,31),"B3"),
 "M7":("295B","M7 · Apr · Edges",D(2027,4,30),"B4"),
 "M8":("295B","M8 · May · Ship",D(2027,5,15),"B4"),
}
S1,S2,S3,S4="S1 Surface","S2 Data","S3 Engine","S4 Platform"
# (month, subsystem, item, status, evidence/notes)
DONE,PART,NS,CHK="Done","Partial","Not started","Needs check"
ITEMS = [
 ("M1","All","Walking skeleton end to end, deployed by CI (weeks 1–3)",PART,"Works end to end locally (re-tested 2026-10-15, 108/108 spans). CI now runs on PRs, but nothing is deployed yet (deploy runs only on main)"),
 ("M1",S1,"OTel GenAI semconv gap analysis",DONE,"docs/semconv-gap-analysis.md"),
 ("M1",S1,"clew.causal.* v0.1 designed, carried on span links",DONE,"contracts/semconv/"),
 ("M1",S1,"Python SDK emitting real OTLP",DONE,"sdk-python/clew/ (S2 sprint)"),
 ("M1",S1,"Fix per-agent-name vector clock → per-instance IDs",DONE,"docs/adr/0003-*"),
 ("M1",S1,"Conformance kit v0",DONE,"sdk-python/clew/conformance.py"),
 ("M1",S2,"Redpanda vs Kafka vs Pub/Sub ADR",DONE,"docs/adr/0001-*"),
 ("M1",S2,"Redpanda stood up; Go OTLP receiver",DONE,"receiver/"),
 ("M1",S2,"Envelope + topic layout partitioned by trace_id",DONE,"contracts/envelope/, docs/adr/0002-*"),
 ("M1",S2,"Harness proving ingest >10k spans/s on one node",DONE,"19.8k spans/s, 0 failures, p99 38 ms (bench/results/blast-local.json). Local laptop, not GKE yet"),
 ("M1",S3,"Causality model: edge types (invoke, handoff, data-dep, retry, fan-in)",DONE,"docs/causal-model.md"),
 ("M1",S3,"Bounded encoding designed",NS,"Vector clock is still an unbounded map (engine/causal/clock.go); not in docs/causal-model.md"),
 ("M1",S3,"Reconstructor as pure library, frozen interface",DONE,"engine/causal/reconstructor.go"),
 ("M1",S3,"Antichain frontier in Go, matched to Python oracle",DONE,"TestMatchesPythonOracle passes (2026-10-15)"),
 ("M1",S3,"Ground-truth fault-injection scenario library",DONE,"engine/ (S2 sprint)"),
 ("M1",S4,"CI: lint → test → build → push → deploy-dev",PART,"First CI run 2026-10-15 on PR #1: lint/test/build jobs 5/5 pass (after fixing the contracts job). build-push + deploy-dev not run yet: they need main, and the GCP_PROJECT repo variable is empty"),
 ("M1",S4,"Terraform: VPC, GKE Standard + Local SSD, Artifact Registry, Secret Manager, GCS, Cloud SQL",DONE,"terraform validate + fmt pass (2026-10-15); all listed resources present. Not applied yet as far as we can see"),
 ("M1",S4,"Control-plane data model + API contract frozen",DONE,"contracts/controlplane/"),
 ("M1",S4,"GCP credit balance confirmed in writing (week 1)",CHK,""),
 ("M2",S1,"OpenInference/OpenLLMetry ingestion + causal enrichment",NS,""),
 ("M2",S1,"LangGraph and LangChain verified end to end",NS,""),
 ("M2",S1,"Decision-event API final",PART,"Decision events added in S2; final?"),
 ("M2",S1,"SDK ships to the Go receiver over OTLP",DONE,"Tested 2026-10-15: make demo sent 108 spans, receiver accepted 108"),
 ("M2",S1,"Console shell + trace list against mocked query contract",NS,"Only S0 skeleton page so far"),
 ("M2",S1,"clew published on TestPyPI",NS,""),
 ("M2",S2,"Batching, compression, backpressure, per-tenant rate limiting",DONE,"receiver/internal/ingest/"),
 ("M2",S2,"Ingest-time dedup",PART,"Dedup happens in ClickHouse (ReplacingMergeTree), not at ingest"),
 ("M2",S2,"ClickHouse cluster 2 shards × 2 replicas",DONE,"deploy/clickhouse-cluster/"),
 ("M2",S2,"Load generator v1 (fan-out, depth, payload, error rate, burst, skew)",PART,"bench/otlpblast/ — which knobs exist?"),
 ("M2",S3,"Streaming reconstruction: incremental, out-of-order tolerant, bounded memory",NS,""),
 ("M2",S3,"Property tests: any arrival order → identical DAG",NS,""),
 ("M2",S3,"Go/Python differential tests in CI",DONE,"TestMatchesPythonOracle runs in CI go job (ci.yml installs Python)"),
 ("M2",S3,"Accuracy-vs-window-size harness",NS,""),
 ("M2",S3,"Query API v1, pooled parameterized SQL",PART,"Draft contract only (contracts/query/)"),
 ("M2",S4,"Control-plane service live: tenant CRUD, rotatable keys, quotas",PART,"Fake + client exist (controlplane/)"),
 ("M2",S4,"Client lib with cache + written fail-open/closed decision",DONE,"controlplane/client (tests pass); decision table in contracts/controlplane/README.md"),
 ("M2",S4,"Prometheus + Grafana + Loki, base dashboards",PART,"/metrics on all services + scrape annotations. No Grafana, Loki or dashboards"),
 ("M3",S1,"Submit clew.causal.* to OTel GenAI semconv SIG",NS,""),
 ("M3",S1,"CrewAI + one more framework verified via OpenInference",NS,""),
 ("M3",S1,"TypeScript SDK v0",NS,""),
 ("M3",S1,"Console: trace detail, waterfall, DAG on real API",NS,""),
 ("M3",S1,"Docs site live",NS,""),
 ("M3",S2,"Stream processor runtime: consumer group, Pebble state, watermarks, idempotent writes",NS,""),
 ("M3",S3,"Critical-path latency attribution",NS,""),
 ("M3",S3,"Root-cause chains",NS,""),
 ("M3",S3,"Query API complete against frozen contract",NS,""),
 ("M3",S4,"Policy engine v1: redaction, retention, sampling at ingest",NS,""),
 ("M3",S4,"Tenant-isolation fuzz suite that blocks PRs",NS,""),
 ("M4",S1,"SDK 0.1.0 on PyPI",NS,"295A gate"),
 ("M4",S1,"Docs site public; conformance kit in CI against live cluster",NS,"295A gate"),
 ("M4",S1,"Console demo-ready",NS,"295A gate"),
 ("M4",S2,"50k spans/s sustained with reconstruction on, p99 ack < 100 ms",NS,"295A gate"),
 ("M4",S2,"Zero loss across broker restart and receiver kill",NS,"295A gate"),
 ("M4",S2,"First reconstruction-tax number; load test automated in CI; runbook",NS,"295A gate"),
 ("M4",S3,"≥99.9% DAG accuracy incl. out-of-order and late spans",NS,"295A gate"),
 ("M4",S3,"Recon lag p95 < 2s (from 20.7s); per-trace memory characterized",NS,"295A gate"),
 ("M4",S3,"Encoding tradeoff curve reported",NS,"295A gate"),
 ("M4",S4,"One-command deploy from CI to GKE",NS,"295A gate"),
 ("M4",S4,"Dashboards, alerts, cost dashboard, budget alerts live",NS,"295A gate"),
 ("M4",S4,"Isolation suite green; secrets in Secret Manager",NS,"295A gate"),
 ("Bridge","All","Report chapters 1–6 drafted from 295A work",NS,""),
 ("Bridge","All","Chase semconv proposal feedback",NS,""),
 ("Bridge","All","Spike embedding model + vector index choice",NS,""),
 ("Bridge","All","Block 2 → 3 handoff docs written",NS,""),
 ("M5",S1,"TS SDK 0.1 on npm; two more frameworks verified",NS,""),
 ("M5",S1,"Console: cross-trace analytics, saved views, trace compare",NS,""),
 ("M5",S1,"Reference prototype for semconv proposal",NS,""),
 ("M5",S2,"Tail sampling driven by policy",NS,""),
 ("M5",S2,"Tiered storage SSD → GCS; large payloads offloaded",NS,""),
 ("M5",S3,"Counterfactual (Shapley) attribution behind a flag",NS,""),
 ("M5",S4,"Console auth (Google OIDC), RBAC, audit log",NS,""),
 ("M5",S4,"SLOs on Prometheus with burn-rate alerting",NS,""),
 ("M6",S1,"Console at scale: 10k-span traces",NS,""),
 ("M6",S1,"Publish SDK overhead benchmark",NS,""),
 ("M6",S2,"150k spans/s with reconstruction on; breaking point documented",NS,""),
 ("M6",S2,"Cost per million spans; chaos under load",NS,""),
 ("M6",S3,"Semantic layer: embeddings, vector store, hybrid query planner",NS,""),
 ("M6",S4,"Incident lifecycle deployed; autoscaling + load shedding",NS,""),
 ("M7",S1,"Semantic-search UI, failure-cluster explorer, SLO/incident views",NS,""),
 ("M7",S1,"Adoption: 2 external OSS projects, 2 outside users, written feedback",NS,""),
 ("M7",S2,"Exactly-once-ish writes proven; retention + compaction",NS,""),
 ("M7",S2,"Recovery objectives measured",NS,""),
 ("M7",S3,"Failure-mode clustering + novel-failure signal",NS,""),
 ("M7",S3,"Query planner cost model + result cache; edge-case traces",NS,""),
 ("M7",S4,"Threat model, scanning, distroless images",NS,""),
 ("M7",S4,"Tenant isolation pen-test; DR drill with RTO/RPO",NS,""),
 ("M8",S1,"1.0 releases, docs polish, screencast, demo rehearsed 3×",NS,""),
 ("M8",S2,"Final benchmark vs Tempo, Jaeger, Langfuse, OTel Collector",NS,""),
 ("M8",S3,"Final accuracy + latency evaluation, ablations",NS,""),
 ("M8",S4,"Production Readiness Review; final ops evaluation",NS,""),
]
def owner(m,sub):
    b=MONTHS[m][3]
    return "All" if (b is None or sub=="All") else ROT[b][sub]

CONTRACTS = [
 (1,"clew-semconv attribute spec","End M1 (v0.1)",D(2026,9,30),DONE,"contracts/semconv/"),
 (2,"OTLP ingest surface","Day 1",D(2026,9,1),DONE,"OpenTelemetry spec"),
 (3,"Internal event envelope + topic layout","End M1",D(2026,9,30),DONE,"contracts/envelope/"),
 (4,"Reconstructor library interface","End M1",D(2026,9,30),DONE,"engine/causal/reconstructor.go"),
 (5,"ClickHouse schema","M2",D(2026,10,31),DONE,"contracts/schema/"),
 (6,"Query API (OpenAPI 3.1)","End M2",D(2026,10,31),PART,"Draft in contracts/query/"),
 (7,"Control-plane API","End M1",D(2026,9,30),DONE,"contracts/controlplane/"),
 (8,"Policy document schema","End M2",D(2026,10,31),NS,""),
 (9,"Telemetry conventions","End M1",D(2026,9,30),DONE,"contracts/telemetry.md"),
 (10,"Benchmark result schema","End M2",D(2026,10,31),NS,""),
]
CHECKPOINTS = [
 ("End of week 3",D(2026,9,21),"Walking skeleton deployed and CI-triggered",PART,"Works locally. CI runs on PRs since 2026-10-15, but no CI deploy yet"),
 ("Within Month 1",D(2026,9,30),"Go receiver → Redpanda at >10k spans/s on one node",DONE,"19.8k spans/s local (bench/results/blast-local.json)"),
 ("Within Month 1",D(2026,9,30),"GKE Standard deploy with Local SSD pool runs from CI",NS,"Terraform is valid. CI deploy job has never run (needs main + GCP_PROJECT variable)"),
 ("Within Month 1",D(2026,9,30),"GCP credit balance confirmed in writing",CHK,""),
 ("Sep 30",D(2026,9,30),"Contracts 1, 3, 4, 7, 9 frozen",DONE,"Frozen in S1"),
 ("Oct 15",D(2026,10,15),"GKE stable enough to deploy to daily",NS,"No CI deploys yet. Plan says: if not, take the managed-instance-group fallback and write an ADR"),
 ("Dec · 295A gate",D(2026,12,15),"All M4 gate items (see Roadmap)",NS,""),
 ("May · 295B",D(2027,5,15),"1.0 shipped, final evaluation, report done",NS,""),
]

# ---------- build ----------
from openpyxl import Workbook
from openpyxl.styles import Font, PatternFill, Alignment, Border, Side
from openpyxl.worksheet.datavalidation import DataValidation
from openpyxl.formatting.rule import CellIsRule, FormulaRule

F = "Arial"
hdr_font = Font(name=F, bold=True, color="FFFFFF")
hdr_fill = PatternFill("solid", fgColor="1F3A5F")
body = Font(name=F)
bold = Font(name=F, bold=True)
input_fill = PatternFill("solid", fgColor="FFF7D6")
thin = Side(style="thin", color="CCCCCC")
box = Border(left=thin, right=thin, top=thin, bottom=thin)
wrap = Alignment(wrap_text=True, vertical="top")

people = ["Saransh", "Vandan", "Neeraja", "Kavan"]
sprints = ["S0", "S1", "S2", "S3"]

tasks = [
 ("S0","Saransh","Python SDK emits a hardcoded OTLP span","sdk-python/examples/skeleton_span.py"),
 ("S0","Saransh","Console page renders the queried rows","console/"),
 ("S1","Saransh","OTel GenAI gap analysis","docs/semconv-gap-analysis.md"),
 ("S1","Saransh","clew.causal.* v0.1 on span links; contract 1 frozen","contracts/semconv/"),
 ("S1","Saransh","Conformance kit v0","sdk-python/clew/conformance.py"),
 ("S2","Saransh","SDK emitting real OTLP","sdk-python/clew/"),
 ("S2","Saransh","Causal identity per agent instance (fixes 273 clock bug)","sdk-python/clew/, docs/adr/0003-*"),
 ("S2","Saransh","Decision events","sdk-python/clew/"),
 ("S0","Vandan","Stub processor (Redpanda → ClickHouse, commit after write)","processor/"),
 ("S0","Vandan","Query endpoint","query/"),
 ("S1","Vandan","Edge types formalized (invoke, handoff, data_dep, retry, fan_in)","docs/causal-model.md"),
 ("S1","Vandan","Contract 4 frozen with a fake","engine/causal/reconstructor.go"),
 ("S2","Vandan","Antichain parent inference ported to Go, matched against Python oracle","engine/"),
 ("S2","Vandan","Ground-truth fault-injection library","engine/"),
 ("S2","Vandan","Query API draft (contract 6)","contracts/query/"),
 ("S0","Neeraja","Go OTLP receiver produces to Redpanda keyed by trace_id","receiver/"),
 ("S1","Neeraja","Redpanda vs Kafka vs Pub/Sub ADR","docs/adr/0001-*"),
 ("S1","Neeraja","Envelope + topic layout (contract 3)","docs/adr/0002-*, contracts/envelope/"),
 ("S2","Neeraja","Batching, zstd, backpressure, per-tenant rate limits","receiver/internal/ingest/"),
 ("S2","Neeraja","ClickHouse schema (contract 5) and 2×2 cluster","contracts/schema/, deploy/clickhouse-cluster/"),
 ("S2","Neeraja","Ingest load tool","bench/otlpblast/"),
 ("S0","Kavan","CI pipeline building and deploying the skeleton",".github/workflows/ci.yml"),
 ("S1","Kavan","Full CI (lint → test → build → push → deploy)",".github/workflows/"),
 ("S1","Kavan","Control-plane contract 7 with fake and client","contracts/controlplane/, controlplane/"),
 ("S1","Kavan","Telemetry contract 9","contracts/telemetry.md"),
 ("S2","Kavan","Terraform: VPC, GKE, Artifact Registry, Secret Manager, GCS, Cloud SQL, WIF, budget alerts","infra/terraform/, docs/adr/0004-*"),
 ("S2","Kavan","k8s manifests","deploy/k8s/"),
]
tasks.sort(key=lambda t: (t[0], people.index(t[1])))

wb = Workbook()

# --- How to use ---
h = wb.active; h.title = "How to use"
lines = [
 ("Clew project tracker · CMPE 295A + 295B", Font(name=F, bold=True, size=14)),
 ("", body),
 ("Tabs", bold),
 ("Overview: the whole year at a glance. What was due by today, and how much of it is done.", body),
 ("Roadmap: every item from the original plan ('Building Clew'), with its due date, owner and status.", body),
 ("Contracts: the 10 interface contracts and when each was due to freeze.", body),
 ("Checkpoints: the go/no-go checks from the plan.", body),
 ("Sprint Matrix / Sprint Log / Sprint Summary: week-to-week sprint tracking.", body),
 ("", body),
 ("Status values", bold),
 ("Done · Partial · In progress · Not started · Needs check (team must confirm) · Dropped", body),
 ("'Late / soon' shows Late (red) when the due date passed, or Due soon (orange) when it's due within 3 weeks. Done and Dropped items stay blank.", body),
 ("", body),
 ("Rules", bold),
 ("1. Never change a Due date or the Planned item text. Add a note instead. That keeps 'planned vs done' honest.", body),
 ("2. Every Done item needs a link in Proof (PR, commit, doc).", body),
 ("3. Update statuses before each advisor meeting.", body),
 ("4. Sprints: add planned tasks to Sprint Log before the sprint (Planned? = Yes). Unplanned work gets Planned? = No.", body),
 ("", body),
 ("Yellow cells = fill these in. Overview and Sprint Matrix are formulas. Don't edit them.", bold),
 ("", body),
 ("Note: statuses were pre-filled from CONTRIBUTIONS.md on 2026-10-15. 'Needs check' rows need a team answer.", body),
 ("Owners follow the rotation plan (see Rotation tab). Due dates are end of month.", body),
]
for i,(t,f) in enumerate(lines,1):
    h.cell(i,1,t).font = f
h.column_dimensions["A"].width = 100

# --- Sprint Log ---
s = wb.create_sheet("Sprint Log")
cols = ["Sprint","Person","Task","Planned?","Status","Proof (PR / link)","Files","Notes"]
widths = [8,12,60,10,13,30,40,30]
for c,(name,w) in enumerate(zip(cols,widths),1):
    cell = s.cell(1,c,name); cell.font=hdr_font; cell.fill=hdr_fill; cell.alignment=Alignment(vertical="center")
    s.column_dimensions[cell.column_letter].width = w
s.freeze_panes = "A2"
r = 2
for sp,p,t,files in tasks:
    for c,v in enumerate([sp,p,t,"Yes","Done","",files,""],1):
        s.cell(r,c,v)
    r += 1
# empty S3 planning rows, 3 per person
for p in people:
    for _ in range(3):
        for c,v in enumerate(["S3",p,"","Yes","Not started","","",""],1):
            s.cell(r,c,v)
        r += 1
LAST = 300
for row in s.iter_rows(min_row=2, max_row=LAST, max_col=len(cols)):
    for cell in row:
        cell.font = body; cell.alignment = wrap; cell.border = box
        cell.fill = input_fill
dv_s = DataValidation(type="list", formula1='"S0,S1,S2,S3,S4,S5,S6,S7,S8,S9,S10"', allow_blank=True)
dv_p = DataValidation(type="list", formula1='"'+",".join(people)+'"', allow_blank=True)
dv_pl = DataValidation(type="list", formula1='"Yes,No"', allow_blank=True)
dv_st = DataValidation(type="list", formula1='"Not started,In progress,Done,Partial,Slipped,Dropped"', allow_blank=True)
for dv,col in [(dv_s,"A"),(dv_p,"B"),(dv_pl,"D"),(dv_st,"E")]:
    s.add_data_validation(dv); dv.add(f"{col}2:{col}{LAST}")
rng = f"E2:E{LAST}"
for val,color in [("Done","C6EFCE"),("Partial","FFEB9C"),("In progress","DDEBF7"),("Slipped","FFC7CE"),("Dropped","D9D9D9")]:
    s.conditional_formatting.add(rng, CellIsRule(operator="equal", formula=[f'"{val}"'], fill=PatternFill("solid", fgColor=color)))
s.auto_filter.ref = f"A1:H{LAST}"

# --- Matrix ---
m = wb.create_sheet("Sprint Matrix")
L = f"'Sprint Log'!$A$2:$A${LAST}"; P = f"'Sprint Log'!$B$2:$B${LAST}"
PL = f"'Sprint Log'!$D$2:$D${LAST}"; ST = f"'Sprint Log'!$E$2:$E${LAST}"
m["A1"] = "Done % of planned tasks"; m["A1"].font = Font(name=F, bold=True, size=13)
def header(row):
    m.cell(row,1,"Person").font=hdr_font; m.cell(row,1).fill=hdr_fill
    for j,sp in enumerate(sprints,2):
        c=m.cell(row,j,sp); c.font=hdr_font; c.fill=hdr_fill; c.alignment=Alignment(horizontal="center")
header(2)
for i,p in enumerate(people,3):
    m.cell(i,1,p).font=bold
    for j,sp in enumerate(sprints,2):
        col = m.cell(2,j).column_letter
        planned = f'COUNTIFS({L},{col}$2,{P},$A{i},{PL},"Yes")'
        done = f'COUNTIFS({L},{col}$2,{P},$A{i},{PL},"Yes",{ST},"Done")'
        c = m.cell(i,j,f'=IF({planned}=0,"",{done}/{planned})')
        c.number_format="0%"; c.font=body; c.alignment=Alignment(horizontal="center"); c.border=box
tr = 3+len(people)
m.cell(tr,1,"Team").font=bold
for j,sp in enumerate(sprints,2):
    col = m.cell(2,j).column_letter
    planned = f'COUNTIFS({L},{col}$2,{PL},"Yes")'
    done = f'COUNTIFS({L},{col}$2,{PL},"Yes",{ST},"Done")'
    c=m.cell(tr,j,f'=IF({planned}=0,"",{done}/{planned})'); c.number_format="0%"; c.font=bold
    c.alignment=Alignment(horizontal="center"); c.border=box
pct = f"B3:{m.cell(tr,1+len(sprints)).coordinate}"
m.conditional_formatting.add(pct, FormulaRule(formula=['AND(ISNUMBER(B3),B3>=0.9)'], fill=PatternFill("solid", fgColor="C6EFCE")))
m.conditional_formatting.add(pct, FormulaRule(formula=['AND(ISNUMBER(B3),B3>=0.6,B3<0.9)'], fill=PatternFill("solid", fgColor="FFEB9C")))
m.conditional_formatting.add(pct, FormulaRule(formula=['AND(ISNUMBER(B3),B3<0.6)'], fill=PatternFill("solid", fgColor="FFC7CE")))

# counts block
r0 = tr+3
blocks = [("Planned", '{PL},"Yes"'), ("Done (planned)", '{PL},"Yes",{ST},"Done"'),
          ("Slipped / Partial", None), ("Unplanned extras", '{PL},"No"')]
m.cell(r0-1,1,"Task counts").font = Font(name=F, bold=True, size=13)
for b,(label,crit) in enumerate(blocks):
    top = r0 + b*(len(people)+2)
    m.cell(top,1,label).font=hdr_font; m.cell(top,1).fill=hdr_fill
    for j,sp in enumerate(sprints,2):
        c=m.cell(top,j,sp); c.font=hdr_font; c.fill=hdr_fill; c.alignment=Alignment(horizontal="center")
    for i,p in enumerate(people,top+1):
        m.cell(i,1,p).font=body
        for j in range(2,2+len(sprints)):
            col = m.cell(top,j).column_letter
            base = f'{L},{col}${top},{P},$A{i}'
            if crit is None:
                f = f'=COUNTIFS({base},{ST},"Slipped")+COUNTIFS({base},{ST},"Partial")'
            else:
                f = f'=COUNTIFS({base},{crit.format(PL=PL,ST=ST)})'
            c=m.cell(i,j,f); c.font=body; c.alignment=Alignment(horizontal="center"); c.border=box
m.column_dimensions["A"].width = 20
for j in range(2,2+len(sprints)):
    m.column_dimensions[m.cell(1,j).column_letter].width = 10
m.cell(tr+1,1,"Green ≥ 90%, yellow 60–89%, red < 60%. Updates from 'Sprint Log'.").font=Font(name=F, italic=True, color="666666")

# --- Sprint Summary ---
ss = wb.create_sheet("Sprint Summary")
cols = ["Sprint","Dates","Goal","What shipped","What slipped and why","Next sprint focus"]
widths = [8,18,40,50,40,40]
for c,(name,w) in enumerate(zip(cols,widths),1):
    cell=ss.cell(1,c,name); cell.font=hdr_font; cell.fill=hdr_fill
    ss.column_dimensions[cell.column_letter].width=w
rows = [
 ("S0","Sep 2026","Walking skeleton end to end","SDK span → receiver → Redpanda → processor → ClickHouse → query → console. CI deploys it.","",""),
 ("S1","Sep–Oct 2026","Freeze contracts between parts","Semconv gap analysis; contracts 1, 3, 4, 7, 9 frozen; edge types defined; full CI; Redpanda ADR.","",""),
 ("S2","Oct 2026","Real data path + infra","SDK sends real OTLP; Go parent inference matches Python; fault-injection lib; receiver batching/backpressure; ClickHouse cluster; Terraform + k8s.","",""),
 ("S3","","","","",""),
]
for i,row in enumerate(rows,2):
    for c,v in enumerate(row,1):
        cell=ss.cell(i,c,v); cell.font=body; cell.alignment=wrap; cell.border=box; cell.fill=input_fill
ss.freeze_panes="A2"

# ---------- roadmap, contracts, checkpoints, overview ----------
STATUSES='"Done,Partial,In progress,Not started,Needs check,Dropped"'
status_colors=[("Done","C6EFCE"),("Partial","FFEB9C"),("In progress","DDEBF7"),("Needs check","F8CBAD"),("Dropped","D9D9D9"),("Not started","EDEDED")]
def headers(ws,cols,widths):
    for c,(name,w) in enumerate(zip(cols,widths),1):
        cell=ws.cell(1,c,name); cell.font=hdr_font; cell.fill=hdr_fill; cell.alignment=Alignment(vertical="center",wrap_text=True)
        ws.column_dimensions[cell.column_letter].width=w
    ws.freeze_panes="A2"
def style_row(ws,r,ncols,inputs):
    for c in range(1,ncols+1):
        cell=ws.cell(r,c); cell.font=body; cell.alignment=wrap; cell.border=box
        if c in inputs: cell.fill=input_fill
def status_fmt(ws,col,last):
    dv=DataValidation(type="list",formula1=STATUSES,allow_blank=True); ws.add_data_validation(dv); dv.add(f"{col}2:{col}{last}")
    for val,color in status_colors:
        ws.conditional_formatting.add(f"{col}2:{col}{last}",CellIsRule(operator="equal",formula=[f'"{val}"'],fill=PatternFill("solid",fgColor=color)))
def late_fmt(ws,col,last):
    ws.conditional_formatting.add(f"{col}2:{col}{last}",CellIsRule(operator="equal",formula=['"Late"'],fill=PatternFill("solid",fgColor="FFC7CE"),font=Font(name=F,bold=True,color="9C0006")))
    ws.conditional_formatting.add(f"{col}2:{col}{last}",CellIsRule(operator="equal",formula=['"Due soon"'],fill=PatternFill("solid",fgColor="FCE4D6"),font=Font(name=F,bold=True,color="C65911")))

# --- Roadmap ---
rm=wb.create_sheet("Roadmap",1)
cols=["Course","Month","Due","Subsystem","Owner","Planned item","Status","Late / soon","Proof (PR / link)","Notes"]
headers(rm,cols,[8,26,12,13,10,60,13,11,28,40])
order=list(MONTHS)
for r,(m_,sub,item,st,note) in enumerate(sorted(ITEMS,key=lambda x:order.index(x[0])),2):
    course,label,due,_=MONTHS[m_]
    vals=[course,label,due,sub,owner(m_,sub),item,st,f'=IF(OR(G{r}="Done",G{r}="Dropped"),"",IF(C{r}<TODAY(),"Late",IF(C{r}<=TODAY()+21,"Due soon","")))',"",note]
    for c,v in enumerate(vals,1): rm.cell(r,c,v)
    rm.cell(r,3).number_format="yyyy-mm-dd"
    style_row(rm,r,len(cols),{7,9,10})
RLAST=len(ITEMS)+1
status_fmt(rm,"G",RLAST+50); late_fmt(rm,"H",RLAST)
rm.auto_filter.ref=f"A1:J{RLAST}"

# --- Contracts ---
ct=wb.create_sheet("Contracts",2)
cols=["#","Contract","Freeze by (plan)","Due","Status","Late / soon","Proof (PR / link)","Notes"]
headers(ct,cols,[5,40,16,12,13,11,28,36])
for r,(n,name,by,due,st,note) in enumerate(CONTRACTS,2):
    for c,v in enumerate([n,name,by,due,st,f'=IF(OR(E{r}="Done",E{r}="Dropped"),"",IF(D{r}<TODAY(),"Late",IF(D{r}<=TODAY()+21,"Due soon","")))',"",note],1): ct.cell(r,c,v)
    ct.cell(r,4).number_format="yyyy-mm-dd"; style_row(ct,r,len(cols),{5,7,8})
CLAST=len(CONTRACTS)+1
status_fmt(ct,"E",CLAST); late_fmt(ct,"F",CLAST)

# --- Checkpoints ---
cp=wb.create_sheet("Checkpoints",3)
cols=["When (plan)","Due","What must be true","Status","Late / soon","Proof (PR / link)","Notes"]
headers(cp,cols,[18,12,55,13,11,28,40])
for r,(w,due,what,st,note) in enumerate(CHECKPOINTS,2):
    for c,v in enumerate([w,due,what,st,f'=IF(OR(D{r}="Done",D{r}="Dropped"),"",IF(B{r}<TODAY(),"Late",IF(B{r}<=TODAY()+21,"Due soon","")))',"",note],1): cp.cell(r,c,v)
    cp.cell(r,2).number_format="yyyy-mm-dd"; style_row(cp,r,len(cols),{4,6,7})
KLAST=len(CHECKPOINTS)+1
status_fmt(cp,"D",KLAST); late_fmt(cp,"E",KLAST)

# --- Rotation ---
ro=wb.create_sheet("Rotation")
cols=["Person","Sep–Oct (block 1)","Nov–Dec (block 2)","Jan","Feb–Mar (block 3)","Apr–May (block 4)","Steward (all year)"]
headers(ro,cols,[12,18,18,10,18,18,22])
stew={"Saransh":"Release & Standards","Vandan":"Correctness","Neeraja":"Build & Quality","Kavan":"Ops & Cost"}
for r,p in enumerate(people,2):
    def sub_of(b): return [s for s,o in ROT[b].items() if o==p][0]
    for c,v in enumerate([p,sub_of("B1"),sub_of("B2"),"Bridge",sub_of("B3"),sub_of("B4"),stew[p]],1): ro.cell(r,c,v)
    style_row(ro,r,len(cols),set())

# --- Overview ---
ov=wb.create_sheet("Overview",1)
ov.column_dimensions["A"].width=30
for col in "BCDEFGH": ov.column_dimensions[col].width=13
ov["A1"]="Clew · where we are vs the plan"; ov["A1"].font=Font(name=F,bold=True,size=14)
ov["A2"]="As of"; ov["B2"]="=TODAY()"; ov["B2"].number_format="yyyy-mm-dd"
for c in ("A2","B2"): ov[c].font=bold
G=f"Roadmap!$G$2:$G${RLAST}"; C=f"Roadmap!$C$2:$C${RLAST}"; B=f"Roadmap!$B$2:$B${RLAST}"
E=f"Roadmap!$E$2:$E${RLAST}"; A=f"Roadmap!$A$2:$A${RLAST}"; H=f"Roadmap!$H$2:$H${RLAST}"
ov["A4"]="Headline"; ov["A4"].font=Font(name=F,bold=True,size=12)
head=[
 ("Items due by today",f'=COUNTIFS({C},"<="&TODAY())'),
 ("…of those, Done",f'=COUNTIFS({C},"<="&TODAY(),{G},"Done")'),
 ("…of those, Late",f'=COUNTIF({H},"Late")'),
 ("On-plan %",f'=IF(B5=0,"",B6/B5)'),
 ("Due in next 3 weeks, not done",f'=COUNTIF({H},"Due soon")'),
 ("Items in the whole plan",f'=COUNTA({G})'),
 ("Done so far (all items)",f'=COUNTIF({G},"Done")'),
 ("Whole-year progress %",f'=IF(B10=0,"",B11/B10)'),
]
for i,(lab,f) in enumerate(head,5):
    ov.cell(i,1,lab).font=body; c=ov.cell(i,2,f); c.font=bold; c.border=box
    if "%" in lab: c.number_format="0%"
ov["C8"]="← share of items due by today that are Done"; ov["C8"].font=Font(name=F,italic=True,color="666666")

r0=15
ov.cell(r0-1,1,"By month (original plan)").font=Font(name=F,bold=True,size=12)
mcols=["Month","Due","Planned","Done","Partial / in progress","Not started","Needs check","Done %"]
for c,n in enumerate(mcols,1):
    cell=ov.cell(r0,c,n); cell.font=hdr_font; cell.fill=hdr_fill; cell.alignment=Alignment(wrap_text=True,horizontal="center")
for i,m_ in enumerate(MONTHS,r0+1):
    label=MONTHS[m_][1]; due=MONTHS[m_][2]
    vals=[label,due,f'=COUNTIF({B},$A{i})',f'=COUNTIFS({B},$A{i},{G},"Done")',
          f'=COUNTIFS({B},$A{i},{G},"Partial")+COUNTIFS({B},$A{i},{G},"In progress")',
          f'=COUNTIFS({B},$A{i},{G},"Not started")',f'=COUNTIFS({B},$A{i},{G},"Needs check")',
          f'=IF(C{i}=0,"",D{i}/C{i})']
    for c,v in enumerate(vals,1):
        cell=ov.cell(i,c,v); cell.font=body; cell.border=box
        if c>1: cell.alignment=Alignment(horizontal="center")
    ov.cell(i,2).number_format="yyyy-mm-dd"; ov.cell(i,8).number_format="0%"
mlast=r0+len(MONTHS)
pr=f"H{r0+1}:H{mlast}"
ov.conditional_formatting.add(pr,FormulaRule(formula=[f'AND(ISNUMBER(H{r0+1}),$B{r0+1}<TODAY(),H{r0+1}<0.6)'],fill=PatternFill("solid",fgColor="FFC7CE")))
ov.conditional_formatting.add(pr,FormulaRule(formula=[f'AND(ISNUMBER(H{r0+1}),$B{r0+1}<TODAY(),H{r0+1}>=0.6,H{r0+1}<0.9)'],fill=PatternFill("solid",fgColor="FFEB9C")))
ov.conditional_formatting.add(pr,FormulaRule(formula=[f'AND(ISNUMBER(H{r0+1}),H{r0+1}>=0.9)'],fill=PatternFill("solid",fgColor="C6EFCE")))
ov.cell(mlast+1,1,"Colors only show once a month's due date has passed. Green ≥ 90%, yellow 60–89%, red < 60%.").font=Font(name=F,italic=True,color="666666")

p0=mlast+4
ov.cell(p0-1,1,"By person (items due by today)").font=Font(name=F,bold=True,size=12)
pcols=["Person","Due by today","Done","Late","Done %","Due soon"]
for c,n in enumerate(pcols,1):
    cell=ov.cell(p0,c,n); cell.font=hdr_font; cell.fill=hdr_fill; cell.alignment=Alignment(horizontal="center")
for i,p in enumerate(people+["All"],p0+1):
    vals=[p,f'=COUNTIFS({E},$A{i},{C},"<="&TODAY())',f'=COUNTIFS({E},$A{i},{C},"<="&TODAY(),{G},"Done")',
          f'=COUNTIFS({E},$A{i},{H},"Late")',f'=IF(B{i}=0,"",C{i}/B{i})',f'=COUNTIFS({E},$A{i},{H},"Due soon")']
    for c,v in enumerate(vals,1):
        cell=ov.cell(i,c,v); cell.font=body; cell.border=box
        if c>1: cell.alignment=Alignment(horizontal="center")
    ov.cell(i,5).number_format="0%"
plast=p0+len(people)+1
ov.cell(plast+1,1,"'All' = shared items like the walking skeleton.").font=Font(name=F,italic=True,color="666666")

c0=plast+4
ov.cell(c0-1,1,"Contracts and checkpoints").font=Font(name=F,bold=True,size=12)
rows=[("Contracts frozen",f'=COUNTIF(Contracts!$E$2:$E${CLAST},"Done")&" of "&COUNTA(Contracts!$E$2:$E${CLAST})'),
      ("Contracts late",f'=COUNTIF(Contracts!$F$2:$F${CLAST},"Late")'),
      ("Checkpoints passed",f'=COUNTIF(Checkpoints!$D$2:$D${KLAST},"Done")&" of "&COUNTA(Checkpoints!$D$2:$D${KLAST})'),
      ("Checkpoints late / unconfirmed",f'=COUNTIF(Checkpoints!$E$2:$E${KLAST},"Late")')]
for i,(lab,f) in enumerate(rows,c0):
    ov.cell(i,1,lab).font=body; c=ov.cell(i,2,f); c.font=bold; c.border=box; c.alignment=Alignment(horizontal="center")

wb.move_sheet("Rotation", offset=0)

wb.save(os.path.join(os.path.dirname(os.path.abspath(__file__)), "Clew Project Tracker.xlsx"))
