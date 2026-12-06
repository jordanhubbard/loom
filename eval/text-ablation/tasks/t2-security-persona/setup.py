"""Nothing to remove: no security-engineer persona exists in the base."""
import pathlib, sys
root = pathlib.Path(sys.argv[1])
assert not (root / "personas/default/security-engineer").exists()
