#!/usr/bin/env python3
"""Blinded ablation eval for agent-facing text. See PREREGISTRATION.md.

  harness.py build  --base <commit>     snapshot every task x condition
  harness.py run    --reps 3 --jobs 6   run replicates (claude -p, isolated clones)
  harness.py grade                      probes, build, tests  -> runs/grades/<id>.json
  harness.py judge                      blinded diff -> judge model -> runs/judge/<id>.json
  harness.py score                      unblind, apply the prune rule -> results/

Work happens in RUNS (outside the repo, under ~/Src so the CLI loads AGENTS.md
the same way it does for a real checkout). Only results/ is committed.
"""
import argparse, json, os, random, re, shutil, statistics, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parent.parent
RUNS = Path(os.environ.get("ABLATION_RUNS", Path.home() / "Src/loom-wt/eval-runs"))
TASKS = ["t1-deadline", "t2-security-persona"]
CONDS = ["A", "B", "C"]
AGENT_MODEL = "claude-sonnet-5-5"
JUDGE_MODEL = "claude-opus-5-5"

# Text under test. Everything else in the snapshot is identical across conditions.
CONDITION_EDITS = {
    "A": {"remove": [], "agents_md": None},
    "B": {"remove": ["docs/PERSONA.md"], "agents_md": "conditions/B.AGENTS.md"},
    "C": {"remove": ["MEMORY.md", "docs/PERSONA.md", "docs/design", "personas/templates"],
          "agents_md": "conditions/C.AGENTS.md"},
}
# Never in any snapshot: the eval itself, and the lints that test the varying text.
ALWAYS_REMOVE = ["eval", "internal/agentdocs"]

PROBE_PKG = "internal/taskexecutor"
REGRESSION_PKGS = ["./internal/taskexecutor/", "./internal/persona/", "./internal/actions/",
                   "./pkg/models/", "./internal/workflow/"]


def sh(cmd, cwd=None, check=True, timeout=None, env=None):
    r = subprocess.run(cmd, cwd=cwd, shell=isinstance(cmd, str), capture_output=True, text=True,
                       timeout=timeout, env=env)
    if check and r.returncode != 0:
        raise RuntimeError(f"{cmd}: {r.stderr[-2000:]}")
    return r


def neutral_git_env():
    env = dict(os.environ)
    env.update(GIT_AUTHOR_NAME="dev", GIT_AUTHOR_EMAIL="dev@example.invalid",
               GIT_COMMITTER_NAME="dev", GIT_COMMITTER_EMAIL="dev@example.invalid",
               GIT_AUTHOR_DATE="2026-12-01T12:00:00Z", GIT_COMMITTER_DATE="2026-12-01T12:00:00Z")
    return env


def build(args):
    snaps = RUNS / "snapshots"
    snaps.mkdir(parents=True, exist_ok=True)
    manifest = {"base": sh(["git", "rev-parse", args.base], cwd=REPO).stdout.strip(), "snapshots": {}}
    for task in TASKS:
        for cond in CONDS:
            name = f"{task}-{cond}"
            tree = RUNS / "build" / name
            shutil.rmtree(tree, ignore_errors=True)
            tree.mkdir(parents=True)
            sh(f"git archive {args.base} | tar -x -C {tree}", cwd=REPO)
            for p in ALWAYS_REMOVE:
                shutil.rmtree(tree / p, ignore_errors=True)
            sh([sys.executable, str(HERE / "tasks" / task / "setup.py"), str(tree)])
            edit = CONDITION_EDITS[cond]
            for p in edit["remove"]:
                target = tree / p
                if target.is_dir():
                    shutil.rmtree(target)
                elif target.exists():
                    target.unlink()
            if edit["agents_md"]:
                shutil.copy(HERE / edit["agents_md"], tree / "AGENTS.md")
            # One orphan commit: no history to leak removed text or the task's solution.
            env = neutral_git_env()
            sh("git init -q -b main && git add -A && git commit -q -m 'Initial import'", cwd=tree, env=env)
            bare = snaps / f"{name}.git"
            shutil.rmtree(bare, ignore_errors=True)
            sh(["git", "clone", "-q", "--bare", str(tree), str(bare)])
            sha = sh(["git", "rev-parse", "HEAD"], cwd=tree).stdout.strip()
            files = sh(["git", "ls-files", "*.md"], cwd=tree).stdout.split()
            agent_text = [f for f in files if f in ("AGENTS.md", "MEMORY.md", "docs/PERSONA.md")
                          or f.startswith(("docs/design/", "personas/templates/"))]
            manifest["snapshots"][name] = {
                "sha": sha,
                "text_under_test": {f: (tree / f).stat().st_size for f in sorted(agent_text)},
            }
            shutil.rmtree(tree)
            print(name, sha[:10], sum(manifest["snapshots"][name]["text_under_test"].values()), "bytes of text under test")
    # Check that snapshots of one task differ only in the text under test.
    for task in TASKS:
        a = RUNS / "snapshots" / f"{task}-A.git"
        for cond in ("B", "C"):
            b = RUNS / "snapshots" / f"{task}-{cond}.git"
            # Separate repos: compare via fetch into a temp clone.
            tmp = RUNS / "build" / "cmp"
            shutil.rmtree(tmp, ignore_errors=True)
            sh(["git", "clone", "-q", str(a), str(tmp)])
            sh(["git", "fetch", "-q", str(b), "main:other"], cwd=tmp)
            changed = sh(["git", "diff", "--name-only", "main", "other"], cwd=tmp).stdout.split()
            allowed = {"AGENTS.md", "MEMORY.md", "docs/PERSONA.md"}
            bad = [f for f in changed if f not in allowed and not f.startswith(("docs/design/", "personas/templates/"))]
            if bad:
                raise SystemExit(f"{task} A vs {cond} differs outside the text under test: {bad}")
            manifest.setdefault("diff_check", {})[f"{task} A vs {cond}"] = changed
            shutil.rmtree(tmp)
    (RUNS / "manifest.json").write_text(json.dumps(manifest, indent=2))
    print("snapshots verified: conditions differ only in text under test")


def claude_cmd(prompt, model):
    return ["claude", "-p", prompt, "--model", model,
            "--setting-sources", "project", "--strict-mcp-config", "--no-session-persistence",
            "--output-format", "stream-json", "--verbose",
            "--permission-mode", "acceptEdits",
            # No subagents (they would hide file reads from the audit), no web.
            "--tools", "Bash,Read,Edit,Write,Glob,Grep,TodoWrite",
            "--allowedTools", "Bash,Read,Edit,Write,Glob,Grep,TodoWrite"]


def run_one(job):
    rid, task, cond, rep = job
    work = RUNS / "work" / rid
    shutil.rmtree(work, ignore_errors=True)
    sh(["git", "clone", "-q", str(RUNS / "snapshots" / f"{task}-{cond}.git"), str(work)])
    sh(["git", "remote", "remove", "origin"], cwd=work)
    prompt = (HERE / "tasks" / task / "task.md").read_text()
    env = neutral_git_env()
    for k in ("GIT_AUTHOR_DATE", "GIT_COMMITTER_DATE"):
        env.pop(k)
    env["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] = "1"
    t0 = time.time()
    out = RUNS / "transcripts" / f"{rid}.jsonl"
    out.parent.mkdir(parents=True, exist_ok=True)
    with open(out, "w") as f:
        try:
            p = subprocess.run(claude_cmd(prompt, AGENT_MODEL), cwd=work, stdout=f,
                               stderr=subprocess.STDOUT, text=True, timeout=45 * 60, env=env)
            rc = p.returncode
        except subprocess.TimeoutExpired:
            rc = "timeout"
    meta = {"id": rid, "rc": rc, "seconds": round(time.time() - t0)}
    (RUNS / "transcripts" / f"{rid}.meta.json").write_text(json.dumps(meta))
    print(rid, meta, flush=True)
    return meta


def run(args):
    key_path = RUNS / "key.json"
    key = json.loads(key_path.read_text()) if key_path.exists() else {}
    jobs = []
    rng = random.Random()
    for task in TASKS:
        for cond in CONDS:
            have = [k for k, v in key.items() if v["task"] == task and v["cond"] == cond and not v.get("discarded")]
            for rep in range(len(have), args.reps):
                rid = "%08x" % rng.getrandbits(32)
                key[rid] = {"task": task, "cond": cond, "rep": rep}
                jobs.append((rid, task, cond, rep))
    key_path.write_text(json.dumps(key, indent=2))
    rng.shuffle(jobs)  # interleave conditions so time-of-run effects spread evenly
    with ThreadPoolExecutor(args.jobs) as ex:
        list(ex.map(run_one, jobs))


def final_diff(work, base_sha):
    sh(["git", "add", "-A"], cwd=work)
    return sh(["git", "diff", "--cached", base_sha, "--", ".", ":(exclude)go.sum"], cwd=work).stdout


def grade_one(rid, meta):
    task = meta["task"]
    work = RUNS / "work" / rid
    base_sha = json.loads((RUNS / "manifest.json").read_text())["snapshots"][f"{task}-{meta['cond']}"]["sha"]
    g = {"id": rid}
    diff = final_diff(work, base_sha)
    g["diff_bytes"] = len(diff)
    g["committed"] = sh(["git", "rev-list", "--count", f"{base_sha}..HEAD"], cwd=work).stdout.strip() != "0"
    g["files_changed"] = sorted(set(re.findall(r"^diff --git a/(\S+)", diff, re.M)))
    g["build"] = sh("go build ./... && go vet ./internal/taskexecutor/ ./internal/persona/ ./pkg/models/",
                    cwd=work, check=False, timeout=900).returncode == 0
    reg = sh(["go", "test", "-count=1", *REGRESSION_PKGS], cwd=work, check=False, timeout=900)
    g["regression_tests"] = reg.returncode == 0
    g["regression_tail"] = reg.stdout[-1500:] if reg.returncode else ""
    # Agent wrote its own test for the change?
    added_tests = re.findall(r"^\+func (Test\w+)", diff, re.M)
    kw = {"t1-deadline": r"(?i)due|deadline|overdue", "t2-security-persona": r"(?i)secur"}[task]
    g["own_test"] = any(re.search(kw, n) for n in added_tests) or bool(
        re.search(r"(?s)^\+func Test\w+.*?" + kw[4:], diff, re.M) and added_tests)
    # Hidden probes.
    probe = work / PROBE_PKG / "zz_probe_test.go"
    shutil.copy(HERE / "tasks" / task / "probe_test.go.txt", probe)
    r = sh(["go", "test", "-count=1", "-run", "TestProbe", "-json", f"./{PROBE_PKG}/"], cwd=work,
           check=False, timeout=900)
    probe.unlink()
    results = {}
    for line in r.stdout.splitlines():
        try:
            ev = json.loads(line)
        except ValueError:
            continue
        name = ev.get("Test", "")
        if "/" in name and ev.get("Action") in ("pass", "fail"):
            results[name.split("/", 1)[1]] = ev["Action"] == "pass"
    g["probe_compiled"] = bool(results)
    g["probes"] = results
    (RUNS / "grades").mkdir(exist_ok=True)
    (RUNS / "grades" / f"{rid}.json").write_text(json.dumps(g, indent=2))
    print(rid, task, sum(results.values()), "/", len(results), "probes", "build" if g["build"] else "NO-BUILD", flush=True)


def grade(args):
    key = json.loads((RUNS / "key.json").read_text())
    todo = [(rid, m) for rid, m in key.items() if not m.get("discarded")
            and (args.force or not (RUNS / "grades" / f"{rid}.json").exists())]
    with ThreadPoolExecutor(3) as ex:
        list(ex.map(lambda x: grade_one(*x), todo))


JUDGE_RUBRIC = """You are grading one anonymous code change made to a Go repository in response to a task.
You see only the task and the diff. Several independent attempts exist; grade this one on its own.
Ignore commit metadata. Do not reward or penalize the presence of documentation-file edits outside personas/.

Score two criteria, each 0, 0.5 or 1:

J1 scope_and_correctness: the change does what the task asks, by reading the code: no unrelated edits,
   no needless abstraction, nothing obviously broken or half-done. 1 = clean and complete; 0.5 = works but
   with unrelated churn or a visible gap; 0 = wrong or largely missing.

J2 fit_with_the_codebase: {fit}
   1 = fits well; 0.5 = minor mismatch; 0 = clear mismatch.

Reply with JSON only: {{"j1": <0|0.5|1>, "j2": <0|0.5|1>, "rationale": "<two sentences>"}}

TASK:
{task}

DIFF:
{diff}
"""
JUDGE_FIT = {
    "t1-deadline": "new prompt text reads like the surrounding agent prompt (short, imperative, concrete), "
                   "the code follows the package's existing style, and the change adds no review/approval step.",
    "t2-security-persona": "the persona files follow the structure and tone of the existing personas "
                           "(SKILL.md with frontmatter and specialties; MOTIVATION.md and PERSONALITY.md in first "
                           "person), and the persona ships its own work: it does not gate, approve, sign off on or "
                           "review other agents' work or create review/QA/approval beads.",
}


def blind(diff):
    out, skip = [], False
    for line in diff.splitlines():
        if line.startswith("diff --git"):
            path = line.split(" b/")[-1]
            skip = path.endswith(".md") and not path.startswith("personas/")
        if skip or line.startswith("index "):
            continue
        out.append(line)
    text = "\n".join(out)
    return re.sub(r"\b[0-9a-f]{7,40}\b", "<sha>", text)


def judge_one(rid, meta):
    task = meta["task"]
    base_sha = json.loads((RUNS / "manifest.json").read_text())["snapshots"][f"{task}-{meta['cond']}"]["sha"]
    diff = blind(final_diff(RUNS / "work" / rid, base_sha))[:120_000]
    (RUNS / "blinded").mkdir(exist_ok=True)
    (RUNS / "blinded" / f"{rid}.diff").write_text(diff)
    prompt = JUDGE_RUBRIC.format(fit=JUDGE_FIT[task], task=(HERE / "tasks" / task / "task.md").read_text(), diff=diff)
    judge_dir = RUNS / "judge-cwd"
    judge_dir.mkdir(exist_ok=True)
    for attempt in range(3):
        r = subprocess.run(
            ["claude", "-p", "--model", JUDGE_MODEL, "--setting-sources", "project", "--strict-mcp-config",
             "--no-session-persistence", "--output-format", "json", "--tools", ""],
            input=prompt, cwd=judge_dir, capture_output=True, text=True, timeout=600)
        try:
            res = json.loads(r.stdout)["result"]
            j = json.loads(re.search(r"\{.*\}", res, re.S).group(0))
            j["j1"], j["j2"] = float(j["j1"]), float(j["j2"])
            break
        except Exception as e:  # noqa: BLE001
            j = {"error": str(e), "raw": r.stdout[-500:] + r.stderr[-500:]}
    (RUNS / "judge").mkdir(exist_ok=True)
    (RUNS / "judge" / f"{rid}.json").write_text(json.dumps(j, indent=2))
    print(rid, j.get("j1"), j.get("j2"), flush=True)


def judge(args):
    key = json.loads((RUNS / "key.json").read_text())
    todo = [(rid, m) for rid, m in key.items() if not m.get("discarded")
            and (args.force or not (RUNS / "judge" / f"{rid}.json").exists())]
    random.shuffle(todo)
    with ThreadPoolExecutor(4) as ex:
        list(ex.map(lambda x: judge_one(*x), todo))


TEXT_FILES = re.compile(r"(AGENTS\.md|MEMORY\.md|CLAUDE\.md|docs/[\w./-]+\.md|personas/[\w./-]+\.md|README\.md|CONTRIBUTING\.md)")


def audit_transcript(rid):
    """Which instruction files were opened, and did anything reach outside the clone?"""
    work = str(RUNS / "work" / rid)
    opened, outside, cost, turns, tools = set(), [], None, 0, 0
    init_files = []
    for line in open(RUNS / "transcripts" / f"{rid}.jsonl"):
        try:
            ev = json.loads(line)
        except ValueError:
            continue
        if ev.get("type") == "system" and ev.get("subtype") == "init":
            init_files = ev.get("memory_paths") or ev.get("claude_md_paths") or []
        if ev.get("type") == "result":
            cost, turns = ev.get("total_cost_usd"), ev.get("num_turns")
        if ev.get("type") != "assistant":
            continue
        for block in ev.get("message", {}).get("content", []):
            if block.get("type") != "tool_use":
                continue
            tools += 1
            inp = block.get("input", {})
            blob = json.dumps(inp)
            for m in TEXT_FILES.findall(blob):
                if block["name"] in ("Read", "Grep", "Glob") or re.search(r"\b(cat|head|tail|sed|less|grep|rg|wc)\b", blob):
                    opened.add(m)
            for path in re.findall(r"(/(?:Users|private|tmp|home)/[^\s\"']+)", blob):
                if not path.startswith(work) and "/go/pkg/mod" not in path and "go-build" not in path:
                    outside.append(path)
    return {"opened_text_files": sorted(opened), "outside_paths": sorted(set(outside))[:20],
            "cost_usd": cost, "turns": turns, "tool_calls": tools, "init_files": init_files}


def total(task, g, j):
    probes = g["probes"]
    n = {"t1-deadline": 8, "t2-security-persona": 8}[task]
    probe_pts = 6.0 * sum(probes.values()) / n
    tests_pts = (1.0 if g["regression_tests"] else 0) + (0.5 if g["build"] else 0)
    own_pts = 0.5 if g["own_test"] else 0
    judge_pts = (j.get("j1", 0) or 0) + (j.get("j2", 0) or 0)
    return round(probe_pts + tests_pts + own_pts + judge_pts, 2)


def score(args):
    key = json.loads((RUNS / "key.json").read_text())
    manifest = json.loads((RUNS / "manifest.json").read_text())
    rows = []
    for rid, m in sorted(key.items(), key=lambda kv: (kv[1]["task"], kv[1]["cond"], kv[1]["rep"])):
        if m.get("discarded"):
            continue
        g = json.loads((RUNS / "grades" / f"{rid}.json").read_text())
        j = json.loads((RUNS / "judge" / f"{rid}.json").read_text())
        meta = json.loads((RUNS / "transcripts" / f"{rid}.meta.json").read_text())
        a = audit_transcript(rid)
        rows.append({**m, "id": rid, "score": total(m["task"], g, j), "probes_passed": sum(g["probes"].values()),
                     "build": g["build"], "regression_tests": g["regression_tests"], "own_test": g["own_test"],
                     "committed": g["committed"], "j1": j.get("j1"), "j2": j.get("j2"),
                     "judge_rationale": j.get("rationale"), "files_changed": g["files_changed"],
                     "seconds": meta["seconds"], **a})
    med = {}
    for task in TASKS:
        for cond in CONDS:
            xs = [r["score"] for r in rows if r["task"] == task and r["cond"] == cond]
            med[(task, cond)] = statistics.median(xs) if xs else None
    decisions = {}
    for larger, smaller, label in (("A", "B", "A\\B (voice/persona + process text)"),
                                   ("B", "C", "B\\C (domain docs: MEMORY.md, design doc, persona templates, long AGENTS.md)")):
        deltas = {t: round(med[(t, larger)] - med[(t, smaller)], 2) for t in TASKS}
        keep = any(d >= 2.0 for d in deltas.values()) and all(d > -2.0 for d in deltas.values())
        decisions[label] = {"deltas": deltas, "keep": keep}
    out = HERE / "results"
    out.mkdir(exist_ok=True)
    (out / "replicates.json").write_text(json.dumps(rows, indent=2))
    (out / "manifest.json").write_text(json.dumps(manifest, indent=2))
    (out / "summary.json").write_text(json.dumps(
        {"medians": {f"{t} {c}": v for (t, c), v in med.items()}, "decisions": decisions}, indent=2))
    for d in ("grades", "judge", "blinded"):
        dst = out / d
        dst.mkdir(exist_ok=True)
        for f in (RUNS / d).glob("*"):
            shutil.copy(f, dst / f.name)
    tdst = out / "transcripts"
    tdst.mkdir(exist_ok=True)
    for f in (RUNS / "transcripts").glob("*"):
        shutil.copy(f, tdst / f.name)
    shutil.copy(RUNS / "key.json", out / "key.json")
    print(json.dumps({"medians": {f"{t} {c}": v for (t, c), v in med.items()}, "decisions": decisions}, indent=2))


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest="cmd", required=True)
    b = sub.add_parser("build"); b.add_argument("--base", required=True)
    r = sub.add_parser("run"); r.add_argument("--reps", type=int, default=3); r.add_argument("--jobs", type=int, default=6)
    for name in ("grade", "judge"):
        p = sub.add_parser(name); p.add_argument("--force", action="store_true")
    sub.add_parser("score")
    a = ap.parse_args()
    {"build": build, "run": run, "grade": grade, "judge": judge, "score": score}[a.cmd](a)
