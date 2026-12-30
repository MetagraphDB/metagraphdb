"""Reproduce the measurements on Linux with a fresh process and DB per trial."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

# Query kind, readers, writers, measured seconds, read and write target rates.
CASES = {
    "mix": ("mix", 16, 4, 4, 0, 0),
    "first": ("first", 16, 4, 3, 0, 0),
    "direct": ("direct", 16, 4, 2, 0, 0),
    "up": ("up", 16, 4, 2, 0, 0),
    "edges": ("edges", 16, 4, 3, 0, 0),
    "wide": ("wide", 16, 4, 3, 0, 0),
    "tree": ("tree", 16, 4, 6, 0, 0),
    "hot": ("hot", 16, 4, 3, 0, 0),
    "move": ("move", 0, 4, 2, 0, 0),
    "fixed": ("mix", 16, 4, 6, 600, 200),
}
# Separate opt-in comparisons at equal offered load for the full scans.
FIXED_SCANS = {
    "widefixed": ("wide", 16, 4, 6, 250, 200),
    "treefixed": ("tree", 16, 4, 6, 100, 200),
    "edgesfixed": ("edges", 16, 4, 6, 600, 200),
}
CONTROLS = {
    "samewrite": ("mix", 16, 4, 4, 0, 0),
    "hotmove": ("hot", 0, 4, 3, 0, 0),
}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("out", type=Path, help="new directory for JSONL files")
    parser.add_argument("--seed", type=Path, help="use or create a pristine blocks seed")
    parser.add_argument("--cases", default=",".join(CASES))
    parser.add_argument("--rounds", type=int, default=3)
    parser.add_argument("--controls", action="store_true")
    parser.add_argument("--check", action="store_true")
    parser.add_argument("--alloc", action="store_true")
    parser.add_argument("--timing", action="store_true", help="collect writer and runtime scheduling diagnostics")
    parser.add_argument("--before", type=Path,
                        help="compare two binaries, using nesting syntax in both")
    args = parser.parse_args()
    if args.before:
        args.before = args.before.resolve()
    args.out.mkdir(exist_ok=True)
    os.environ["GOMAXPROCS"] = "4"
    with tempfile.TemporaryDirectory() as d:
        exe = Path(d) / "bench"
        subprocess.run(["go", "build", "-o", exe, "."], check=True)
        seed = args.seed or Path(d) / "seed"
        if not seed.exists():
            subprocess.run([exe, "-mode", "seed", "-path", seed], check=True)

        def trial(flags, binary=exe):
            with tempfile.TemporaryDirectory(dir=d) as td:
                dest = Path(td) / "db"
                shutil.copytree(seed, dest)
                proc = subprocess.run(
                    [binary, "-path", dest, *map(str, flags)], text=True, capture_output=True
                )
                if proc.returncode:
                    raise RuntimeError(proc.stderr[-3000:])
                return proc.stdout

        def measure(filename, cases):
            with (args.out / filename).open("x") as out:
                for num in range(1, args.rounds + 1):
                    for index, (name, spec) in enumerate(cases.items()):
                        mode, nr, nw, seconds, rr, wr = spec
                        for v in ([0, 1] if (index + num) % 2 else [1, 0]):
                            flags = [
                                "-round", num, "-mode", mode, "-readers", nr,
                                "-writers", nw, "-duration", f"{seconds}s",
                                "-rrate", rr, "-wrate", wr,
                            ]
                            if args.timing:
                                flags.append("-timing")
                            if v or args.before:
                                flags.append("-newread")
                                if name != "samewrite":
                                    flags.append("-newwrite")
                            binary = args.before if args.before and not v else exe
                            row = json.loads(trial(flags, binary))
                            label = "new" if v else "old"
                            if args.before:
                                label = "after" if v else "before"
                                row["Variant"] = label
                            row["Case"] = name
                            print(json.dumps(row), file=out, flush=True)
                            rates = [round(row[k]["QPS"]) for k in ("Read", "Write")]
                            print(num, name, label, *rates, flush=True)

        if args.cases:
            available = {**CASES, **FIXED_SCANS}
            measure("runs.jsonl", {k: available[k] for k in args.cases.split(",")})
        if args.controls:
            measure("controls.jsonl", CONTROLS)
        if args.alloc:
            if args.before:
                with (args.out / "before-alloc.jsonl").open("x") as out:
                    out.write(trial(["-mode", "alloc"], args.before))
            data = trial(["-mode", "alloc"])
            with (args.out / "alloc.jsonl").open("x") as out:
                out.write(data)
        if args.check:
            trial(["-mode", "check"])
            print("All 512 trees verified", flush=True)


if __name__ == "__main__":
    main()
