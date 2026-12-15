"""Mirror the local Backlog.md task cycle to GitHub Issues (ISSUE-277).

Backlog.md stays the record of truth: every command writes it first and only then mirrors
to GitHub. There is no queue: what still has to be sent is the difference between the local
record and the state saved in the map after the last successful push, so an offline or
failed run is simply retried by the next command.

Mirroring is active only once backlog/github.json exists (created by github_migrate.py
--apply); ISSUE_GITHUB=0 turns it off.
"""
import contextlib
import fcntl
import hashlib
import json
import os
import re
import shlex
import subprocess
import sys

TIMEOUT = 30
ACCEPTED = "Accepted by the user"
CRITERIA_HEADING = "## Acceptance criteria"
# "Aberta" has no label: an open issue without a status label is just open.
STATUS_LABELS = {"Planejada": "status:planned", "Em andamento": "status:in-progress",
                 "Aguardando aceite": "status:awaiting-acceptance", "Done": "status:done"}
TYPE_LABELS = {"docs": "documentation"}
AREA_LABELS = {"ingestao": "ingest", "catalogo": "catalog", "imagens": "images", "banco": "database",
               "validacao": "validation", "processo": "process", "operacao": "operations"}
MILESTONES = {"m-6": "0.x maintenance", "m-8": "TuneTrail 1.0", "m-9": "Phase 0 · Foundation",
              "m-10": "Phase 1 · Responsive UI", "m-11": "Phase 2 · Reliable ingest",
              "m-12": "Phase 3 · Integrations", "m-13": "Phase 4 · Insights",
              "m-14": "Phase 5 · Sharing", "m-15": "Phase 6 · Operations"}
# The repository is public: text matching any of these never leaves the machine.
LEAKS = [(r"/Users/|/home/[a-z]|~/", "caminho da máquina"),
         (r"backlog/|estudos-locais|\.agents/", "referência a arquivo local"),
         (r"[\w.+-]+@[\w-]+\.[A-Za-z]{2,}", "e-mail"),
         (r"(?<![\w`./])@[A-Za-z]", "menção a usuário (@nome)")]


class GitHubError(Exception):
    """gh failed: offline, no access, Issues disabled or gh missing."""


class Unpublishable(Exception):
    """The local text is not fit for a public repository."""


def gh(*args, body=None):
    # Every call is bounded so a dead network never hangs the local workflow.
    cmd = shlex.split(os.environ.get("GH_BIN", "gh")) + [str(a) for a in args]
    try:
        result = subprocess.run(cmd, input=body, capture_output=True, text=True, errors="replace", timeout=TIMEOUT)
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise GitHubError(str(exc))
    if result.returncode != 0:
        raise GitHubError((result.stderr or result.stdout).strip() or f"gh terminou com {result.returncode}")
    return result.stdout.strip()


def check_publishable(*texts):
    found = [label for pattern, label in LEAKS if any(re.search(pattern, t) for t in texts)]
    if found:
        raise Unpublishable(", ".join(found))


def labels_for(record):
    labels = [TYPE_LABELS.get(record["type"], record["type"])] if record["type"] else []
    labels += [AREA_LABELS.get(name, name) for name in record["labels"]]
    if record["priority"]:
        labels.append(f"priority:{record['priority']}")
    return labels


def compose(description, criteria, depends=()):
    # criteria is a list of (checked, text); the acceptance box is always a task-list item.
    parts = [description.strip()]
    if criteria:
        parts.append(CRITERIA_HEADING + "\n" + "\n".join(f"- [{'x' if done else ' '}] {text}" for done, text in criteria))
    parts.append(f"## Acceptance\n- [ ] {ACCEPTED}")
    if depends:
        parts.append("Depends on: " + ", ".join(depends))
    return "\n\n".join(p for p in parts if p) + "\n"


def tick_criteria(body, criteria, previously):
    """Apply local check marks to the issue's criteria list without touching other ticks.

    previously holds the indexes this tool had ticked: only those may be unticked again.
    Nothing changes when the list no longer has the same size as the local one.
    """
    start = body.rfind(CRITERIA_HEADING)
    if start < 0:
        return body
    end = body.find("\n## ", start + len(CRITERIA_HEADING))
    end = len(body) if end < 0 else end
    boxes = list(re.finditer(r"^- \[([ xX])\]", body[start:end], re.M))
    if len(boxes) != len(criteria):
        return body
    section = list(body[start:end])
    for index, (box, (done, _)) in enumerate(zip(boxes, criteria)):
        if done:
            section[box.start(1)] = "x"
        elif index in previously:
            section[box.start(1)] = " "
    return body[:start] + "".join(section) + body[end:]


def tick_acceptance(body, accepted, was_accepted):
    # A box the user ticked on GitHub is left alone unless this tool had ticked it (reopen).
    if not accepted and not was_accepted:
        return body
    return re.sub(rf"^- \[[ xX]\] {ACCEPTED}", f"- [{'x' if accepted else ' '}] {ACCEPTED}", body, flags=re.M)


def is_accepted_on(body):
    return bool(re.search(rf"^- \[[xX]\] {ACCEPTED}", body or "", re.M))


class Mirror:
    def __init__(self, root, load):
        # load(ref) returns the local record of a task, or None when it no longer exists.
        self.root = root
        self.path = root / "backlog/github.json"
        self.load = load
        self._issues = None
        self._labels = None
        self._milestones = None

    def enabled(self):
        return os.environ.get("ISSUE_GITHUB") != "0" and self.path.exists()

    def read(self):
        data = json.loads(self.path.read_text()) if self.path.exists() else {}
        data.setdefault("repo", None)
        data.setdefault("issues", {})
        return data

    def write(self, data):
        tmp = self.path.with_suffix(".json.tmp")
        tmp.write_text(json.dumps(data, indent=2, sort_keys=True, ensure_ascii=False) + "\n")
        os.replace(tmp, self.path)

    @contextlib.contextmanager
    def lock(self):
        # backlog/ is shared by every worktree: serialize agents so none creates an issue twice.
        with open(self.root / "backlog/.github.lock", "w") as handle:
            fcntl.flock(handle, fcntl.LOCK_EX)
            yield

    def warn(self, message):
        print(f"AVISO GitHub: {message}", file=sys.stderr)

    # --- GitHub reads and writes -------------------------------------------------

    def own_issues(self, repo):
        # Only issues opened by this account: anyone may open one on a public repository.
        if self._issues is None:
            self._issues = json.loads(gh("issue", "list", "-R", repo, "--author", "@me", "--state", "all",
                                         "--limit", "1000", "--json", "number,title,body,state"))
        return self._issues

    def find(self, repo, ref):
        # Recovers the number when the map was lost or a create succeeded without an answer.
        found = [i["number"] for i in self.own_issues(repo) if re.match(rf"{ref}(?!\d)", i["title"])]
        return min(found) if found else None

    def ensure_labels(self, repo, names):
        if self._labels is None:
            self._labels = {l["name"] for l in json.loads(gh("label", "list", "-R", repo, "--limit", "200", "--json", "name"))}
        for name in names:
            if name not in self._labels:
                gh("label", "create", name, "-R", repo, "--color", "ededed", "--force")
                self._labels.add(name)

    def ensure_milestone(self, repo, title):
        if self._milestones is None:
            listed = gh("api", f"repos/{repo}/milestones?state=all&per_page=100")
            self._milestones = {m["title"] for m in json.loads(listed)}
        if title not in self._milestones:
            gh("api", f"repos/{repo}/milestones", "-f", f"title={title}")
            self._milestones.add(title)

    def create(self, repo, title, body, labels, milestone):
        check_publishable(title, body)
        args = ["issue", "create", "-R", repo, "--title", title, "--body-file", "-"]
        self.ensure_labels(repo, labels)
        for label in labels:
            args += ["--label", label]
        if milestone:
            self.ensure_milestone(repo, milestone)
            args += ["--milestone", milestone]
        out = gh(*args, body=body)
        match = re.search(r"/issues/(\d+)\s*$", out)
        if not match:
            raise GitHubError(f"não foi possível ler o número da issue criada: {out}")
        self._issues = None
        return int(match[1])

    # --- Synchronisation ---------------------------------------------------------

    def state(self, entry, record):
        # Everything derived from the local record that must be reflected on GitHub.
        state = {"status": record["status"], "done": record["status"] == "Done" and record["accepted"],
                 "checked": [i for i, (done, _) in enumerate(record["criteria"]) if done],
                 "version": record["version"]}
        if entry.get("source") == "local":
            text = json.dumps([record["title"], record["description"], [t for _, t in record["criteria"]]])
            state["text"] = hashlib.sha256(text.encode()).hexdigest()[:16]
        return state

    def update(self, repo, ref, entry, record, state):
        number = entry["number"]
        old = entry.get("synced") or {}
        issue = json.loads(gh("issue", "view", number, "-R", repo, "--json", "title,body,state,labels,comments"))
        current = issue["body"].replace("\r\n", "\n")
        body = current
        edit = []
        # Issues born from a local task follow its text; migrated ones keep the English translation.
        if old and old.get("text") != state.get("text"):
            ticked = set(re.findall(r"^- \[[xX]\] (.*)$", current, re.M))
            criteria = [(done or text in ticked, text) for done, text in record["criteria"]]
            title = f"{ref}: {record['title']}"
            body = compose(record["description"], criteria)
            if is_accepted_on(current):
                body = tick_acceptance(body, True, False)
            check_publishable(title, body)
            if title != issue["title"]:
                edit += ["--title", title]
        body = tick_criteria(body, record["criteria"], old.get("checked", []))
        body = tick_acceptance(body, state["done"], old.get("done"))
        if body != current:
            edit += ["--body-file", "-"]
        status = state["status"]
        if status == "Done" and not state["done"]:
            # Acceptance rule: a Done task without an "Aceite" comment is still awaiting it.
            status = "Aguardando aceite"
            self.warn(f"{ref} está Done sem comentário 'Aceite'; a issue #{number} continua aberta")
        wanted = STATUS_LABELS.get(status)
        names = {l["name"] for l in issue["labels"]}
        for name in sorted(names):
            if name.startswith("status:") and name != wanted:
                edit += ["--remove-label", name]
        if wanted and wanted not in names:
            self.ensure_labels(repo, [wanted])
            edit += ["--add-label", wanted]
        if edit:
            gh("issue", "edit", number, "-R", repo, *edit, body=body if "--body-file" in edit else None)
        if state["version"] and state["version"] != old.get("version"):
            note = f"Included in version {state['version']}."
            if not any(c["body"].strip() == note for c in issue["comments"]):
                gh("issue", "comment", number, "-R", repo, "--body-file", "-", body=note)
        if state["done"] and issue["state"] == "OPEN":
            gh("issue", "close", number, "-R", repo, "--reason", "completed")
        elif old.get("done") and not state["done"] and issue["state"] == "CLOSED":
            gh("issue", "reopen", number, "-R", repo)

    def push(self, data, ref):
        entry = data["issues"][ref]
        record = None if entry.get("local") else self.load(ref)
        if record is None:
            return
        repo = data["repo"]
        state = self.state(entry, record)
        if entry.get("number") and entry.get("synced") == state:
            return
        if not entry.get("number"):
            entry["number"] = self.find(repo, ref) or self.create(
                repo, f"{ref}: {record['title']}", compose(record["description"], record["criteria"]),
                labels_for(record), MILESTONES.get(record["milestone"], ""))
            self.write(data)
            print(f"GitHub: {ref} → {repo}#{entry['number']}")
        self.update(repo, ref, entry, record, state)
        entry["synced"] = state
        self.write(data)

    def register(self, ref, local_only=False):
        # Remember a task created by this tool; number None means "still to be opened".
        if not self.enabled():
            return
        try:
            with self.lock():
                data = self.read()
                data["issues"].setdefault(ref, {"local": True} if local_only else {"number": None, "source": "local"})
                self.write(data)
        except (OSError, ValueError) as exc:
            self.warn(f"{ref} não entrou no mapa ({exc}); rode make issue.sync ISSUE={ref}")

    def flush(self):
        """Send every pending difference. Never raises: the local record is already saved."""
        if not self.enabled():
            return
        try:
            with self.lock():
                data = self.read()
                failures = 0
                for ref in sorted(data["issues"]):
                    try:
                        self.push(data, ref)
                        failures = 0
                    except Unpublishable as exc:
                        self.warn(f"{ref} não foi enviada: o texto tem {exc}. Corrija a tarefa local")
                    except GitHubError as exc:
                        self.warn(f"não atualizado ({ref}: {exc}). O registro local está salvo; "
                                  "o próximo make issue.* (ou make issue.sync) reenvia")
                        # One broken issue (deleted, say) must not hold the others back; three
                        # failures in a row mean the network or the access is gone.
                        failures += 1
                        if failures == 3:
                            return
        except (OSError, ValueError, KeyError) as exc:
            self.warn(f"mapa {self.path.name} inutilizável ({exc}); o registro local está salvo")

    def report(self, open_refs):
        # Differences that need a human decision; nothing here changes either side.
        data = self.read()
        mapped = {e.get("number"): ref for ref, e in data["issues"].items() if e.get("number")}
        lines = [f"{ref}: tarefa aberta sem issue (make issue.sync ISSUE={ref} para criar)"
                 for ref in open_refs if ref not in data["issues"]]
        try:
            issues = self.own_issues(data["repo"])
        except GitHubError as exc:
            self.warn(f"não foi possível comparar ({exc})")
            return lines
        for issue in issues:
            ref = mapped.get(issue["number"])
            if not ref:
                if not re.match(r"[A-Z]+-\d+", issue["title"]):
                    lines.append(f"#{issue['number']} {issue['title']}: issue sem cópia local")
            elif ref in open_refs:
                if issue["state"] == "CLOSED":
                    lines.append(f"{ref}: #{issue['number']} está fechada no GitHub, mas aberta aqui")
                elif is_accepted_on(issue["body"]):
                    lines.append(f"{ref}: aceite marcado na #{issue['number']}; confirme e rode make issue.accept")
        return lines
