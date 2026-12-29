"""Select complete license sections for the union of the supplied Go binaries."""
from pathlib import Path
import re
import subprocess
import sys

if len(sys.argv) < 2:
    raise SystemExit("Expected at least one Go binary")
required = {"Go"}
for binary in sys.argv[1:]:
    info = subprocess.check_output(["go", "version", "-m", binary], text=True)
    modules = re.findall(r"^\s*dep\s+(\S+)\s+(\S+)", info, re.M)
    if not modules or "\t=>\t" in info:
        raise SystemExit(f"Cannot verify module licenses for {binary}")
    required.update(f"{path} {version}" for path, version in modules)

notices = Path("THIRD_PARTY_NOTICES.txt").read_text(encoding="utf-8")
header, *sections = re.split(r"(?=^={72}\n.+ / .+\n={72}$)", notices, flags=re.M)
included = set()
output = [header]
for section in sections:
    module = section.splitlines()[1].split(" / ", 1)[0]
    if module in required:
        included.add(module)
        output.append(section)
if required != included:
    raise SystemExit(f"Missing licenses for {sorted(required - included)}")
sys.stdout.buffer.write("".join(output).encode("utf-8"))
