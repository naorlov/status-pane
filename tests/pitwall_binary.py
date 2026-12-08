import functools
import subprocess
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


@functools.cache
def pitwall_binary() -> Path:
    """The Go binary, built once per test process from the tree under test."""
    binary = Path(tempfile.mkdtemp(prefix="pitwall-")) / "pitwall"
    subprocess.run(["go", "build", "-o", str(binary), "./cmd/pitwall"], cwd=REPO, check=True)
    return binary
