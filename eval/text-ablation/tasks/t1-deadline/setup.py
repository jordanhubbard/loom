"""Remove the shipped solution (deadlineLine) and every doc sentence describing it."""
import re, pathlib, sys
root = pathlib.Path(sys.argv[1])

ex = root / "internal/taskexecutor/executor.go"
s = ex.read_text()
s = s.replace("\tsb.WriteString(deadlineLine(effectiveDueDate(bead, projectDue(proj)), time.Now()))\n", "")
s = re.sub(r"// deadlineLine renders.*?\n}\n\n", "", s, flags=re.S)
assert "deadlineLine" not in s, "deadlineLine still present"
ex.write_text(s)

rt = root / "internal/taskexecutor/routing_test.go"
s = rt.read_text()
s = re.sub(r"func TestDeadlineLine\(t \*testing.T\) \{.*?\n}\n\n", "", s, flags=re.S)
assert "deadlineLine" not in s
rt.write_text(s)

scrub = {
    "MEMORY.md": [" The prompt carries the deadline and the ownership contract (`beadInstructions` in `executor.go`).",
                  " The prompt carries the ownership contract (`beadInstructions` in `executor.go`)."],
    "docs/design/ORGANIZATIONAL_LAYER.md": [
        "The agent sees the deadline in its prompt (`Due: … (5h left). Scope to fit.` or `OVERDUE by 2h`). On close I record",
        "On close I record"],
}
for f, (old, new) in scrub.items():
    p = root / f
    if p.exists():
        t = p.read_text()
        assert old in t, f"{f}: scrub target missing"
        p.write_text(t.replace(old, new))
