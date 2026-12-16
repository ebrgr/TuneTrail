#!/usr/bin/env python3
"""Prepare an Orca worktree for dsh-tui: backlog links without private studies and a .env copy.

Usage: prepare-worktree.py <worktree>. Create the worktree with `--setup skip`, so that
scripts/orca-setup.sh does not link the whole backlog/ folder.
"""
import os
import shutil
import sys
from pathlib import Path

MAIN = Path(__file__).resolve().parents[2]
PRIVATE = "estudos-locais"


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    work = Path(sys.argv[1]).resolve()
    if work == MAIN or not (work / ".git").is_file():
        sys.exit(f"{work} is not a linked worktree")
    if os.path.lexists(work / "backlog"):
        sys.exit(f"{work}/backlog already exists; nothing changed")
    # Real backlog/ and backlog/docs/ folders, one link per entry, private studies left out.
    (work / "backlog" / "docs").mkdir(parents=True)
    for source, target in ((MAIN / "backlog", work / "backlog"), (MAIN / "backlog" / "docs", work / "backlog" / "docs")):
        for entry in source.iterdir():
            if entry.name not in ("docs", PRIVATE, ".DS_Store"):
                (target / entry.name).symlink_to(entry)
    # Copied, never linked: the agent must not change the main .env.
    if (MAIN / ".env").is_file():
        shutil.copy(MAIN / ".env", work / ".env")
    print(f"ready: {work}")
    print(f"launch: dsh-tui --patch {MAIN}/.agents/deepseek/sandbox.patch.yml")


if __name__ == "__main__":
    main()
