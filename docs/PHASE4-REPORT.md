# Phase 4 — Build & Test Report

Built 2026-12-04 in this VM, continuing from Phase 3 (cec3ab4). Every
result below is from a command actually run here. Nothing is claimed
without a run behind it; fake vs real is labelled throughout.

> **Numbering note:** this "Phase 4" is the Phase 3 report's *Next*
> (KVM VMs on the Proxmox driver). Plan v2 §15's own Phase 4 bundles
> containers + VMs + the Runtime clock; the LXC half shipped in
> Phase 2, this phase is the KVM half. The Runtime clock / lapse
> lifecycle remains unbuilt (it belongs with the queue/limbo work).

## What was built

### 1. QEMU/KVM support in the Proxmox driver (`proxmox.go`)
The same driver instance now serves both kinds behind the existing
`Provisioner` interface. `Create` dispatches on workload kind;
lifecycle calls dispatch on the provider-ID prefix — `pve:` = LXC
(Phase 2 legacy), `pveq:` = QEMU — so a mixed fleet works through one
cached per-node driver.

- **Clone path (primary):** when the workload carries a template VMID,
  `POST /nodes/{node}/qemu/{tpl}/clone` (full clone onto the
  configured storage) → task wait → `PUT .../qemu/{id}/config` with
  the requested cores/memory/name and cloud-init fields → boot-disk
  **resize** (`POST .../resize`, scsi0) when the requested disk
  exceeds the template's own disk. Clones cannot shrink; the service
  rejects smaller disks up front.
- **Direct-create fallback:** with no template configured,
  `POST /nodes/{node}/qemu` with a fresh disk, `virtio` net on the
  configured bridge, `ostype=l26`, the driver's `VMISO` install media
  when set, and a cloud-init drive (ide2) when cloud-init fields are
  present.
- **Size mapping:** the VM gets exactly the requested size (cores =
  ceil(CPU%/100), RAM/disk as requested). The DECIDED 2× charge stays
  where it always was — the pool reservation (`Workload.Cost`) —
  never a node-side size.
- **Cloud-init:** `ciuser` / `cipassword` / `sshkeys` (URL-escaped per
  the API convention) + `ipconfig0=ip=dhcp` are passed to the node at
  create. The **password is write-only**: it is never persisted (no DB
  column, `json:"-"`), never returned by the API (asserted by test).
  User + SSH keys are public material and are stored.
- **Lifecycle:** start via `status/start`; **stop = `status/stop`
  (hard stop) — a documented choice**: the alternative,
  `status/shutdown`, waits on guest ACPI/guest-agent cooperation that
  a freshly cloned cloud image may not provide, so the platform's
  Stop is the deterministic hard stop. Delete stops a running VM
  first (Proxmox refuses otherwise), then deletes. Status maps
  `status/current` → running/stopped. `VMConfig()` reads the live
  config back (name, cores, memory, boot disk, ostype, ciuser).
- **Failure cleanup:** any failure after the VMID exists (clone task
  failure, config error, resize failure) deletes the half-created VM
  before the error returns — the same guarantee as LXC create.

**Node-side requirement (operator):** a template VM with the
catalogue's VMID must exist on each Proxmox node, built from the
matching cloud image, marked as a template, with cloud-init
installed. If it doesn't exist, the clone fails on the node and the
error propagates with nothing left behind (tested).

### 2. VM template catalogue as data (`vmtemplates.go`, `GET /api/vm-templates`)
Two entries: **Debian 13** (template VMID **9001**) and **Ubuntu
24.04 LTS** (VMID **9002**) — the VMIDs are placeholders/config: the
operator prepares templates with these VMIDs or edits the catalogue.
Each entry carries the template's own disk size (5120 MB), minimums
and defaults sized for the starter pool: defaults 50% / 512 MB /
5120 MB reserve at 2× = exactly the whole starter pool; minimums
25/256/5120 (Debian) and 50/512/5120 (Ubuntu). Service-side
validation: unknown template, template on a container, below-minimum
sizes, and disk below the template's disk are all clean 400s;
sizes left at 0 take the defaults. Cloud-init fields on a non-VM
kind are rejected. Workloads persist `ci_user` + `ssh_keys` (new
columns on both store dialects).

### 3. Routing rules
- VMs route **only** to Proxmox nodes: auto → the online Proxmox node
  with the most free RAM; explicit `proxmox` with no online node is a
  clean validation error with **nothing persisted and the pool
  untouched**; explicit `agent` for a VM is rejected, and an auto VM
  with only an agent node online still lands on **mock** — never on a
  Docker agent.
- With no Proxmox node online, auto VMs use the mock driver and the
  panel badges them "Mock driver" — never silently presented as real.
- The Phase 2 assertion "explicit proxmox + VM is rejected" was
  **updated**: Phase 4 supersedes it (VM + explicit proxmox now routes
  to the node as KVM, provider `pveq:`…).

### 4. Fake Proxmox API — QEMU endpoints (`proxmox_fake_test.go`)
The in-repo fake now implements the QEMU surface the driver uses:
create, clone (copies the source config, drops the template flag,
retargets storage), config PUT (merge) + GET, resize, status
current/start/stop, delete, plus failure injection
(`FailVMCreateTask`, `FailResize`) and `SeedTemplate(vmid, diskGB)`
to install operator-style templates.

### 5. Panel UI
- Create flow for kind = VM: **VM template picker** (selecting a
  template applies its defaults and shows an info line: node-side
  template VMID, template disk, minimums, and the honest note that
  the pool reserves 2× while the VM gets exactly the requested size),
  an **Engine selector** (Auto — Proxmox KVM when a node is online,
  otherwise Mock / Mock / Proxmox KVM), and cloud-init user /
  password (labelled write-only) / SSH keys fields.
- `engineLabel` is kind-aware and honest: Proxmox VM → **"Proxmox
  KVM"**, Proxmox container → "Proxmox LXC", mock → "Mock driver".
- Workload cards show the VM template, provider ID (`pveq:…`) and
  cloud-init user. Design system unchanged.

## Test evidence (exact commands, as run)

### Go — full suite
- `cd api && go test -count=1 ./...` → **63 PASS, 0 FAIL, 1 SKIP**
  (64 tests total). All Phase 0–3 tests stay green (51 of the 63).
- The 1 SKIP is the env-gated `TestPostgresRealIntegration` — **run
  for real again this phase** (embedded-Postgres server from the
  earlier setup, restarted as user `nobody`, port 15433):
  `SCP_TEST_PG_DSN='host=localhost port=15433 ...' go test -run
  TestPostgresRealIntegration` → **PASS (1.14 s)** — the Phase 4
  schema (new `ci_user`/`ssh_keys` columns) migrates and runs on real
  Postgres. Effective result: **64/64 PASS**.
- `go vet ./...` clean, `gofmt -l .` clean.
- `go test -race -count=1 ./...` → **ok, no races** (37 s in `scp`).

New tests (12):
- **Driver vs fake API (5):** full clone lifecycle (create from
  template 9001 → config read-back matches the *requested* mapping:
  150% → 2 cores, 512 MB, disk resized 5G → `local-lvm:10`, ciuser +
  sshkeys passed through → status stopped → start → running → stop →
  delete-while-running leaves only the template); direct-create
  fallback (ISO attached on ide0, cloud-init drive on ide2, sizes
  exact); clone-task failure → driver deletes the half-created VM
  (node holds template only); resize failure → same cleanup; cloning
  a template VMID that was never prepared on the node fails and
  leaves nothing.
- **Service (6):** VM catalogue contents + validation (unknown
  template, template-on-container, below-minimum, shrink-below-
  template-disk, cloud-init-on-container, defaults applied with the
  pool at exactly 100/1024/10240 used); end-to-end KVM routing
  through the service (driver/node/provider `pveq:`, pool charged
  2× = 50/512/10240 while the node VM holds the requested 1 core /
  256 MB, lifecycle start/stop/delete land on the fake); explicit
  proxmox with no node → clean error + 0 workloads + pool 0/0/0, and
  auto → mock fallback; VM never routes to an agent (explicit agent
  rejected; auto with only an agent node online → mock); clone-task
  failure through the service → error, 0 workloads persisted, pool
  0/0/0, node holds template only; **break-it race**: 8 concurrent
  full-pool VM creates through the KVM path — exactly 1 winner,
  exactly 1 cloned VM on the node.
- **HTTP (1):** `GET /api/vm-templates` is 401 unauthenticated and
  lists both templates when authenticated; VM create from a template
  over HTTP returns template_id/driver/ci_user — and **no
  ci_password field anywhere in the response**.

### Frontend — `cd web`
- `npm test` (Vitest) → **16/16 PASS** (Phase 3's 12 + 4 new:
  engineLabel KVM vs mock, VM template picker appears for VM kind and
  applies defaults + shows the template VMID, cloud-init fields
  present, VM card shows template + `pveq:` provider ID + KVM badge).
- `npm run build` → **PASS** (tsc + vite; dist 246.4 kB / 75.5 kB gzip).

### Screenshot gate — `tools/screenshot/shoot.mjs` (Chrome for Testing)
Extended for Phase 4: the workloads capture sequence now also
switches the create form to VM and selects the Debian 13 template,
producing a dedicated `workloads-vm-*` capture. Fresh server + seeded
nodes (offline Proxmox + heartbeated-online agent, as in Phase 3) →
**12 screenshots** in `docs/qa/` (dashboard, workloads, workloads-vm,
nodes × 1440/768/390), visually read back: at 1440 the VM form shows
the template picker with defaults applied (50 / 512 / 5120), the
engine selector ("Auto — Proxmox KVM…"), cloud-init fields and the
template info line naming VMID 9001; at 390 px the form stacks, the
picker stays usable and the bottom nav is present. **Gate: PASS.**

## Failures encountered and fixed
- This VM has no `go` on the default PATH — the toolchain lives at
  `~/workspace/tools/go/bin` (as in earlier phases); all runs used it.
- First seeding attempt for the screenshot gate hit "node name
  taken": a leftover server process from an earlier phase was still
  listening on :18081 with its own database. Killed it, restarted
  against a fresh DB, re-seeded — environment issue, not an app bug.
- First compile of the new tests referenced a non-existent helper
  (`newFakeDocker`); fixed to the Phase 3 `newAgentStack` helper.
- The Phase 2 test asserting VM+proxmox rejection passed *for the
  wrong reason* before the fake grew QEMU endpoints (the create
  failed on a 404 from the fake). It now asserts the real Phase 4
  behaviour (routes to the node, `pveq:` provider, VM on the node).

## Honest limits — fake vs real
- **No real Proxmox node exists in this environment.** The QEMU
  driver is real code, tested only against the in-repo fake Proxmox
  API. Real-node differences are **not** verified: exact clone/task
  semantics, whether config PUT returns a task on a given version,
  cloud-init drive handling on direct create, the assumption that the
  boot disk is `scsi0` (templates built on `virtio0` would need the
  resize target made configurable), storage/template naming, and API
  token permission quirks. A real-node KVM test is an **owner-side
  gate**, alongside the still-open real-node LXC and real-Docker
  gates.
- The cipassword is write-only by design: it cannot be re-applied on
  a later re-clone/reinstall (there is no such flow yet), and it is
  visible in the node's own config while the VM exists — that is how
  Proxmox cloud-init works, not something the panel can hide.
- Template VMIDs 9001/9002 are placeholders. Nothing in the panel yet
  verifies a template actually exists on a node before a create is
  attempted — a missing template fails at clone time on the node
  (cleanly, with rollback), not at pick time.
- Stop is a hard stop for VMs (documented above); graceful shutdown
  is not offered.
- docker-compose remains **not boot-tested** (no Docker in this VM).
- Discord link remains simulated (unchanged from Phase 1).

## What's next (Phase 5)
Per the trajectory: the queue / limbo / backups work (Plan v2
Phase 3) and the Runtime clock that Plan v2's Phase 4 gate needs,
then enforcement wiring into the claim centre / economy (Plan v2
Phases 5–6). The owner-side gate list grows by one: a **real Proxmox
node** test now covers both drivers on it — LXC (Phase 2) and KVM
cloning from a real template (Phase 4).
