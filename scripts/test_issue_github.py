"""Exercise the GitHub mirror and migration against a fake gh, never the network (ISSUE-277)."""
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).parent

# In-memory GitHub kept in a JSON file; FAKE_GH_OFFLINE makes every call fail.
FAKE_GH = r'''#!/usr/bin/env python3
import json, os, sys
a = sys.argv[1:]
store = os.environ["FAKE_GH_STATE"]
if os.environ.get("FAKE_GH_OFFLINE"):
    sys.exit("error connecting to api.github.com")
s = json.load(open(store))
opt = lambda name: a[a.index(name) + 1]
opts = lambda name: [a[i + 1] for i, v in enumerate(a) if v == name]
s["calls"].append(a)
def issue():
    return s["issues"][int(a[2]) - 1]
out = ""
if a[:2] == ["repo", "view"]:
    out = json.dumps({"hasIssuesEnabled": s["enabled"], "visibility": "PUBLIC"})
else:
    assert "-R" in a or a[0] == "api", "every call must name the repository: %r" % a
    if a[:2] == ["issue", "list"]:
        out = json.dumps([i for i in s["issues"] if i["mine"]])
    elif a[:2] == ["issue", "create"]:
        n = len(s["issues"]) + 1
        s["issues"].append({"number": n, "title": opt("--title"), "body": sys.stdin.read(), "state": "OPEN",
                            "labels": [{"name": v} for v in opts("--label")], "comments": [], "mine": True,
                            "milestone": opt("--milestone") if "--milestone" in a else ""})
        out = "https://github.com/me/repo/issues/%d" % n
    elif a[:2] == ["issue", "view"]:
        out = json.dumps(issue())
    elif a[:2] == ["issue", "edit"]:
        i = issue()
        if "--title" in a:
            i["title"] = opt("--title")
        if "--body-file" in a:
            i["body"] = sys.stdin.read()
        i["labels"] = [l for l in i["labels"] if l["name"] not in opts("--remove-label")]
        i["labels"] += [{"name": v} for v in opts("--add-label")]
    elif a[:2] == ["issue", "close"]:
        issue()["state"] = "CLOSED"
    elif a[:2] == ["issue", "reopen"]:
        issue()["state"] = "OPEN"
    elif a[:2] == ["issue", "comment"]:
        issue()["comments"].append({"body": sys.stdin.read()})
    elif a[:2] == ["label", "list"]:
        out = json.dumps([{"name": v} for v in s["labels"]])
    elif a[:2] == ["label", "create"]:
        s["labels"].append(a[2])
    elif a[0] == "api" and "-f" in a:
        s["milestones"].append(opt("-f").split("=", 1)[1])
    elif a[0] == "api":
        out = json.dumps([{"title": v} for v in s["milestones"]])
    else:
        sys.exit("unknown command %r" % a)
json.dump(s, open(store, "w"))
print(out)
'''

# Creates and edits task files the way Backlog.md lays them out.
FAKE_BACKLOG = r'''#!/usr/bin/env python3
import sys, glob, re
args = sys.argv[1:]
opt = lambda name: args[args.index(name) + 1]
if args[1] == "create":
    num = re.match(r"(\d+)", args[2])[1]
    open("backlog/tasks/issue-%s - x.md" % num, "w").write(
        "---\nid: ISSUE-%s\ntitle: %s\nstatus: Aberta\ntype: %s\nlabels: []\n---\n\n"
        "<!-- SECTION:DESCRIPTION:BEGIN -->\n%s\n<!-- SECTION:DESCRIPTION:END -->\n\n"
        "<!-- COMMENTS:BEGIN -->\n<!-- COMMENTS:END -->\n"
        % (num, args[2], opt("--type"), opt("-d") if "-d" in args else ""))
    print("Task ISSUE-%s created" % num)
    sys.exit()
num = re.sub(r"\D", "", args[2]).zfill(3)
path = glob.glob("backlog/tasks/*-%s - *.md" % num)[0]
text = open(path).read()
if "-s" in args:
    text = re.sub(r"^status: .*$", "status: " + opt("-s"), text, count=1, flags=re.M)
if "--comment" in args:
    text = text.replace("<!-- COMMENTS:END -->", opt("--comment") + "\n<!-- COMMENTS:END -->")
open(path, "w").write(text)
'''


class MirrorTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name) / "repo"
        (self.root / "scripts").mkdir(parents=True)
        (self.root / "backlog/tasks").mkdir(parents=True)
        (self.root / "en").mkdir()
        for name in ("issue.py", "issue_github.py", "github_migrate.py"):
            (self.root / "scripts" / name).write_text((HERE / name).read_text())
        for name, source in (("gh", FAKE_GH), ("backlog", FAKE_BACKLOG)):
            (Path(temp.name) / name).write_text(source)
        self.state = Path(temp.name) / "gh.json"
        self.state.write_text(json.dumps({"enabled": True, "issues": [], "labels": ["bug"], "milestones": [], "calls": []}))
        self.env = {**os.environ, "GH_BIN": f"{sys.executable} {temp.name}/gh",
                    "BACKLOG_BIN": f"{sys.executable} {temp.name}/backlog",
                    "FAKE_GH_STATE": str(self.state), "ISSUE_AUTHOR": "test"}
        self.env.pop("ISSUE_GITHUB", None)
        self.env.pop("FAKE_GH_OFFLINE", None)
        subprocess.run(["git", "init", "-q"], cwd=self.root, check=True)
        subprocess.run(["git", "remote", "add", "origin", "https://github.com/me/repo.git"], cwd=self.root, check=True)
        subprocess.run(["git", "remote", "add", "upstream", "https://github.com/them/repo.git"], cwd=self.root, check=True)

    # --- helpers -----------------------------------------------------------------

    def task(self, num, status="Aberta", comments="", criteria="- [ ] #1 Funciona", depends="[]"):
        (self.root / f"backlog/tasks/issue-{num} - x.md").write_text(
            f"---\nid: ISSUE-{num}\ntitle: {num} — Título local\nstatus: {status}\ntype: bug\n"
            f"labels:\n  - ingestao\nmilestone: m-12\ndependencies: {depends}\npriority: low\n---\n\n"
            f"<!-- SECTION:DESCRIPTION:BEGIN -->\nDescrição.\n<!-- SECTION:DESCRIPTION:END -->\n\n"
            f"<!-- AC:BEGIN -->\n{criteria}\n<!-- AC:END -->\n\n"
            f"<!-- COMMENTS:BEGIN -->\n{comments}\n<!-- COMMENTS:END -->\n")

    def english(self, num, publish="yes", depends="", text="Description."):
        (self.root / f"en/ISSUE-{num}.md").write_text(
            f"---\nid: ISSUE-{num}\ntitle: English title\nlabels: bug, ingest\nmilestone: Phase 3 · Integrations\n"
            f"depends_on: {depends}\npublish: {publish}\n---\n{text}\n\n## Acceptance criteria\n- [ ] It works\n")

    def script(self, name, *args, **env):
        return subprocess.run([sys.executable, f"scripts/{name}", *args], cwd=self.root,
                              env={**self.env, **env}, capture_output=True, text=True)

    def migrate(self, *args, **env):
        return self.script("github_migrate.py", "--dir", "en", *args, **env)

    def cycle(self, *args, **env):
        result = self.script("issue.py", *args, **env)
        self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
        return result

    def github(self):
        return json.loads(self.state.read_text())

    def issues(self):
        return self.github()["issues"]

    def labels(self, number=1):
        return {l["name"] for l in self.issues()[number - 1]["labels"]}

    def mapping(self):
        return json.loads((self.root / "backlog/github.json").read_text())["issues"]

    def activate(self):
        (self.root / "backlog/github.json").write_text(json.dumps({"repo": "me/repo", "issues": {}}))

    # --- migration ---------------------------------------------------------------

    def test_dry_run_is_the_default_and_touches_nothing(self):
        self.task("001")
        self.english("001")
        result = self.migrate()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("ISSUE-001 [criar]", result.stdout)
        self.assertEqual(self.github()["calls"], [])
        self.assertFalse((self.root / "backlog/github.json").exists())

    def test_apply_creates_once_and_links_dependencies(self):
        self.task("001", depends="[]")
        self.task("002", status="Em andamento")
        self.task("003")
        self.english("001", depends="ISSUE-002")
        self.english("002")
        self.english("003", publish="no")
        for _ in range(2):
            result = self.migrate("--apply")
            self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
        self.assertEqual([i["title"] for i in self.issues()],
                         ["ISSUE-001: English title", "ISSUE-002: English title"])
        self.assertIn("Depends on: ISSUE-002 (#2)\n", self.issues()[0]["body"])
        self.assertIn("status:in-progress", self.labels(2))
        self.assertEqual(self.issues()[0]["milestone"], "Phase 3 · Integrations")
        self.assertEqual(self.mapping()["ISSUE-003"], {"local": True})

    def test_apply_adopts_own_issue_but_not_a_strangers(self):
        self.task("001")
        self.english("001")
        state = self.github()
        for number, mine in ((1, False), (2, True)):
            state["issues"].append({"number": number, "title": "ISSUE-001: x", "body": "", "state": "OPEN",
                                    "labels": [], "comments": [], "mine": mine})
        self.state.write_text(json.dumps(state))
        self.assertEqual(self.migrate("--apply").returncode, 0)
        self.assertEqual(self.mapping()["ISSUE-001"]["number"], 2)
        self.assertEqual(len(self.issues()), 2)

    def test_apply_refuses_disabled_issues_and_the_parent_project(self):
        self.task("001")
        self.english("001")
        refused = self.migrate("--apply", "--repo", "them/repo")
        self.assertIn("recusado", refused.stderr)
        state = self.github()
        state["enabled"] = False
        self.state.write_text(json.dumps(state))
        self.assertIn("Issues desativadas", self.migrate("--apply").stderr)
        self.assertEqual(self.issues(), [])
        self.assertFalse((self.root / "backlog/github.json").exists())

    def test_apply_refuses_private_text(self):
        self.task("001")
        for text in ("See backlog/evidencias/x.", "In /Users/someone/x.", "Ask a@example.com.", "Ping @someone."):
            self.english("001", text=text)
            result = self.migrate("--apply")
            self.assertIn("não publicável", result.stderr, text)
        self.assertEqual(self.github()["calls"], [])

    # --- cycle -------------------------------------------------------------------

    def test_without_the_map_the_cycle_never_calls_gh(self):
        self.cycle("new", "Local bug")
        self.cycle("sync")
        self.assertEqual(self.github()["calls"], [])

    def test_new_opens_issue_and_acceptance_closes_it(self):
        self.activate()
        self.cycle("new", "English bug", "--description", "Broken.")
        self.assertEqual(self.issues()[0]["title"], "ISSUE-001: English bug")
        self.assertIn("- [ ] Accepted by the user", self.issues()[0]["body"])
        self.cycle("accept", "1", "-m", "approved")
        issue = self.issues()[0]
        self.assertEqual(issue["state"], "CLOSED")
        self.assertIn("- [x] Accepted by the user", issue["body"])
        self.assertIn("status:done", self.labels())

    def test_done_without_acceptance_stays_open(self):
        self.activate()
        self.task("001", status="Done", comments="Verificação: ok.")
        self.cycle("sync", "1")
        self.assertEqual(self.issues()[0]["state"], "OPEN")
        self.assertIn("status:awaiting-acceptance", self.labels())
        self.assertIn("- [ ] Accepted by the user", self.issues()[0]["body"])

    def test_reopen_and_published_version(self):
        self.activate()
        self.task("001", status="Done", comments="Aceite: ok.\nPublicação: versão 0.0.8 (tag).",
                  criteria="- [x] #1 Funciona")
        self.cycle("sync", "1")
        self.cycle("sync")
        self.assertEqual([c["body"] for c in self.issues()[0]["comments"]], ["Included in version 0.0.8."])
        self.task("001", status="Em andamento", criteria="- [ ] #1 Funciona")
        self.cycle("sync")
        self.assertEqual(self.issues()[0]["state"], "OPEN")
        self.assertNotIn("[x]", self.issues()[0]["body"])

    def test_offline_keeps_local_record_and_next_run_sends_it(self):
        self.activate()
        result = self.cycle("new", "Offline bug", FAKE_GH_OFFLINE="1")
        self.assertIn("registro local está salvo", result.stderr)
        self.assertTrue((self.root / "backlog/tasks/issue-001 - x.md").exists())
        self.assertIsNone(self.mapping()["ISSUE-001"]["number"])
        self.cycle("accept", "1", "-m", "ok", FAKE_GH_OFFLINE="1")
        self.assertEqual(self.issues(), [])
        self.cycle("sync")
        self.assertEqual(len(self.issues()), 1)
        self.assertEqual(self.issues()[0]["state"], "CLOSED")

    def test_a_deleted_issue_does_not_hold_the_others_back(self):
        (self.root / "backlog/github.json").write_text(json.dumps(
            {"repo": "me/repo", "issues": {"ISSUE-001": {"number": 99}, "ISSUE-002": {"number": None, "source": "local"}}}))
        self.task("001")
        self.task("002")
        self.assertIn("ISSUE-001", self.cycle("sync").stderr)
        self.assertEqual([i["title"] for i in self.issues()], ["ISSUE-002: Título local"])

    def test_local_and_private_tasks_are_not_sent(self):
        self.activate()
        self.cycle("new", "Security bug", "--local")
        result = self.cycle("new", "Leaky bug", "--description", "See /Users/someone.")
        self.assertIn("não foi enviada", result.stderr)
        self.assertEqual(self.issues(), [])

    def test_sync_keeps_a_tick_made_on_github_and_reports_it(self):
        self.task("001")
        self.english("001")
        self.assertEqual(self.migrate("--apply").returncode, 0)
        state = self.github()
        state["issues"][0]["body"] = state["issues"][0]["body"].replace("[ ] Accepted", "[x] Accepted")
        self.state.write_text(json.dumps(state))
        self.task("001", status="Em andamento")
        result = self.cycle("sync")
        self.assertIn("aceite marcado na #1", result.stdout)
        self.assertIn("- [x] Accepted by the user", self.issues()[0]["body"])
        # The English translation is never overwritten by the local text.
        self.assertIn("Description.", self.issues()[0]["body"])
        self.assertIn("status: Em andamento", (self.root / "backlog/tasks/issue-001 - x.md").read_text())


if __name__ == "__main__":
    unittest.main()
