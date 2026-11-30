# Mutation testing

Decision: ADR 0034, "Test tooling". Build step: 8.19. Files: `backend/.gremlins.yaml`, `backend/scripts/mutation.sh`, `.github/workflows/mutation.yml`.

## What it is

Line coverage says a test ran a line. It does not say the test would notice if the line were wrong. Mutation testing changes the code on purpose, one small change at a time (a `<` becomes `<=`, a `+` becomes `-`), and runs the tests of that package. A test that fails has **killed** the mutant. If every test still passes, the mutant **lived**: the rule is covered but not checked.

We run [gremlins](https://github.com/go-gremlins/gremlins) over `backend/internal/domain`, the packages that hold the rules (phases, pricing, dates, money). It is a tool, not a module dependency: the script installs a pinned version with `go install` into `backend/bin/tools/`, which git ignores.

| Word | Meaning |
| --- | --- |
| Killed | A test failed with the mutation. Good. |
| Lived | All tests passed with the mutation. A missing or weak assertion. |
| Not covered | No test runs that line, so the mutant is not even tried. |
| Timed out | The tests ran past the limit (a mutation that loops, or a busy machine). Counted in neither group. |
| **Efficacy** | killed / (killed + lived). The number the floor applies to. |
| **Mutant coverage** | (killed + lived) / all mutants. How much of the code the tests reach. |

Mutations enabled: arithmetic base (`+` to `-`), conditional boundary (`<` to `<=`), conditional negation (`==` to `!=`), increment/decrement and invert negatives. The others gremlins offers are left off to keep the run short and the survivors meaningful.

## How to run it

```bash
cd backend
./scripts/mutation.sh                      # the nightly run, with the committed floor
MUTATION_FLOOR=95 ./scripts/mutation.sh    # a stricter floor, for one run
GREMLINS_VERSION=v0.6.0 ./scripts/mutation.sh   # the pinned default; change it in the script to upgrade
```

It needs Go on `PATH` (the module's own toolchain is picked up). A full run took about 5.6 minutes on the host below, with 4 workers. For one package while you write tests:

```bash
cd backend && bin/tools/gremlins-v0.6.0/gremlins unleash ./internal/domain/workflow
```

The path is a **directory**, not a `./...` pattern: gremlins walks the packages below it. The report goes to `backend/bin/mutation.json` (every mutant with its file, line and status). The summary prints at the end and the script exits non-zero when efficacy is under the floor (gremlins exit code 10).

**Never on pull requests.** A run takes minutes of CPU, so it runs only from the nightly workflow (04:17 UTC) and by hand (`workflow_dispatch`). It fails the nightly run, not a PR.

### Two gremlins v0.6.0 traps

- `--threshold-efficacy` on the command line is ignored (exit 0 below it). Only `unleash.threshold.efficacy` in the config file is enforced. So the floor lives in `.gremlins.yaml`, and `MUTATION_FLOOR` writes a temporary copy of the file.
- `test-cpu` is passed to `go test` as the single argument `-cpu 1`, so every test run fails and **every mutant looks killed** (a false 100%). Leave it unset. A good check after changing the config: add a function and a test that calls it without asserting, and see that its mutant lives.

## The first run

| | |
| --- | --- |
| Date | 2026-11-29 (run ended 2026-11-30 03:02 UTC) |
| Commit | `2930707` (main) plus the step 8.19 files |
| Host | AMD Ryzen 7 5800X3D (8 cores, 16 threads), 19 GB RAM, WSL2, go1.27.0, gremlins v0.6.0, 4 workers |
| Duration | 5 minutes 35 seconds |
| Mutants | 1,677 (1,481 tried, 196 not covered) |
| Killed | 1,376 |
| Lived | 104 |
| Timed out | 1 |
| Not covered | 196 |
| **Efficacy** | **92.97%** |
| **Mutant coverage** | **88.31%** |

The timeout coefficient matters. At 5, 457 of 1,481 mutants timed out, because the limit is the coefficient times the coverage run's time and that run is only a second or two; at 30 one did. A timed-out mutant counts toward neither side of the efficacy, so too low a value hides the real score.

Two more runs with the committed config gave the same 104 lived mutants (92.97% and 92.98%; the one timed-out mutant is killed on a quieter run) in 5.0 and 5.2 minutes, and one run with `MUTATION_FLOOR=99` failed with exit 10 as it should.

A GitHub runner has 2 to 4 vCPUs and is slower than this host. Expect the nightly run at roughly 10 to 20 minutes. Record the first nightly run's duration here when it has run.

## The floor

The floor is **87%** efficacy, 5 points under the first run (92.97 minus 5, rounded down). It lives in `backend/.gremlins.yaml` (`unleash.threshold.efficacy`). A nightly run under it fails and says so.

To raise it: when a few nightly runs in a row score well above the floor (after tests were added for the survivors below), change the number in `.gremlins.yaml` to 5 points under the new steady score, rounded down, in the same PR as the tests. Never lower it to get a run green; add the missing assertion or, if the mutant is equivalent (the change cannot alter behaviour), say why in the PR.

## Where the survivors are

Lived mutants per package in the first run, most first. The efficacy is of tried mutants (killed plus lived). This is a hint for test work, not a to-do list written here.

| Package | Lived | Not covered | Efficacy |
| --- | --- | --- | --- |
| `order` | 24 | 37 | 91.8% |
| `shared` | 18 | 0 | 90.0% |
| `workflow` | 14 | 6 | 82.5% |
| `inventory` | 12 | 35 | 86.0% |
| `identity` | 8 | 12 | 91.1% |
| `catalog` | 7 | 25 | 96.9% |
| `audit` | 6 | 1 | 89.7% |
| `purchasing` | 5 | 24 | 95.3% |
| `portal` | 4 | 26 | 96.6% |
| `schedule` | 3 | 0 | 94.4% |
| `production` | 2 | 9 | 96.0% |
| `customer` | 1 | 4 | 97.1% |
| `supplier`, `tenancy` | 0 | 1, 16 | 100% |

The files with the most survivors: `shared/money.go` (13), `workflow/validate.go` (11), `inventory/movement.go` (10), `order/line.go` (8), `order/pricing.go` (6), `audit/explain.go` (6). Money and pricing are the ones where a boundary that goes unchecked costs real money, so start there. `inventory`, `order` and `portal` also have the most code no test reaches (not covered), which `backend/bin/mutation.json` lists by line.
