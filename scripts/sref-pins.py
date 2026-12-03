"""Inspect or update Core's SREF integration revisions as a set."""

import argparse
import json
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
DECLARATION = ROOT / "integration/sref.json"
REPOSITORIES = ("sref", "sref-reader", "sref-writer")


def git(root, *args):
    return subprocess.check_output(
        ("git", "-C", str(root), *args), text=True, stderr=subprocess.PIPE
    ).strip()


def write_declaration(data):
    fd, name = tempfile.mkstemp(dir=DECLARATION.parent)
    temporary = Path(name)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as stream:
            stream.write(json.dumps(data, indent=2) + "\n")
        temporary.chmod(DECLARATION.stat().st_mode & 0o777)
        temporary.replace(DECLARATION)
    finally:
        temporary.unlink(missing_ok=True)


def revisions(root, ref):
    manifest = json.loads(git(root, "show", f"{ref}:conformance/manifest.json"))
    registry = json.loads(git(root, "show", f"{ref}:registry/units.json"))
    if manifest["unit_registry_version"] != registry["version"]:
        raise ValueError("SREF conformance and unit registry versions differ")
    return {
        "version": manifest["sref_version"],
        "unit_registry_version": registry["version"],
    }


def compare(root, name, pin, target):
    if pin == target:
        return
    counts = git(root, "rev-list", "--left-right", "--count", f"{pin}...{target}")
    only_pin, only_target = counts.split()
    print(f"  Commits only in pin: {only_pin}. Commits only in target: {only_target}.")
    for line in git(root, "log", "--oneline", f"{pin}..{target}").splitlines():
        print(f"  {line}")
    if name == "sref":
        paths = git(
            root,
            "diff",
            "--name-only",
            pin,
            target,
            "--",
            "registry",
            "schema",
            "conformance",
            "spec.md",
        )
        for path in paths.splitlines():
            print(f"  {path}")


def run(args):
    data = json.loads(DECLARATION.read_text(encoding="utf-8"))
    ref = "refs/remotes/origin/main" if args.mode == "drift" else "HEAD"
    first = args.sref.resolve()
    roots = (
        first,
        args.reader or first.with_name("sref-reader"),
        args.writer or first.with_name("sref-writer"),
    )
    updates = {}
    errors = []
    for name, root in zip(REPOSITORIES, roots):
        root = root.resolve()
        key = name.replace("-", "_")
        try:
            pin = data[key]["commit"]
            if not re.fullmatch(r"[0-9a-f]{40}", pin):
                raise ValueError("expected a full commit hash")
            if Path(git(root, "rev-parse", "--show-toplevel")).resolve() != root:
                raise ValueError("expected the root of a Git checkout")
            if not args.write:
                git(root, "cat-file", "-e", f"{pin}^{{commit}}")
            target = pin
            if args.verify:
                print(f"{name}: {pin} (pin in {root})")
            else:
                target = git(root, "rev-parse", "--verify", f"{ref}^{{commit}}")
                print(f"{name}: {pin} (pin), {target} ({ref} in {root})")
                if not args.write:
                    compare(root, name, pin, target)
            update = {"commit": target}
            if name == "sref":
                if args.write:
                    update.update(revisions(root, target))
                else:
                    version_fields = revisions(root, pin)
                    if any(
                        data[key].get(field) != value
                        for field, value in version_fields.items()
                    ):
                        raise ValueError(
                            "declared versions differ from the pinned revision"
                        )
                    update.update(
                        version_fields if target == pin else revisions(root, target)
                    )
            updates[key] = update
        except (
            KeyError,
            TypeError,
            ValueError,
            subprocess.CalledProcessError,
        ) as error:
            detail = getattr(error, "stderr", None) or str(error)
            errors.append(f"{name} ({root}): {detail.strip()}")
    for error in errors:
        print(error, file=sys.stderr)
    if errors:
        return 2

    changed = any(
        any(data[key].get(field) != value for field, value in update.items())
        for key, update in updates.items()
    )
    if args.write and changed:
        for key, update in updates.items():
            data[key].update(update)
        write_declaration(data)
        print("Updated the three SREF integration pins. Run just sref-integration.")
    return int(changed and not args.write)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("pin", "drift"))
    parser.add_argument("sref", nargs="?", type=Path, default=ROOT.parent / "sref")
    parser.add_argument("reader", nargs="?", type=Path)
    parser.add_argument("writer", nargs="?", type=Path)
    options = parser.add_mutually_exclusive_group()
    options.add_argument(
        "--write", action="store_true", help="pin all three checkout HEADs"
    )
    options.add_argument(
        "--verify", action="store_true", help="verify the declared commits and versions"
    )
    args = parser.parse_intermixed_args()
    if (args.write or args.verify) and args.mode != "pin":
        parser.error("--write and --verify are only available in pin mode")
    try:
        return run(args)
    except (OSError, ValueError) as error:
        print(error, file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
