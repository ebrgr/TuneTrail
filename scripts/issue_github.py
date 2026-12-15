"""GitHub Issues as the record of the tasks that live there (ISSUE-277).

A task is either local (Backlog.md only) or on GitHub (the issue is the only record; its
local copy is archived). backlog/github.json maps ISSUE-NNN to the issue number and is the
switch: without it, or with ISSUE_GITHUB=0, nothing here is used.

Status is a `status:*` label, acceptance is a task-list box in the body, and a closed issue
is a Done task. Every call names the repository explicitly: this one is a fork, and gh could
otherwise pick the original project.
"""
import contextlib
import fcntl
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
LABEL_STATUS = {v: k for k, v in STATUS_LABELS.items()}
TYPE_LABELS = {"docs": "documentation"}
TYPES = {"bug", "feature", "enhancement", "documentation", "chore", "spike", "task"}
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
    """The text is not fit for a public repository."""


def gh(*args, body=None):
    # Every call is bounded so a dead network never hangs the workflow.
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


def labels_for(type_, areas=(), priority=""):
    labels = [TYPE_LABELS.get(type_, type_)] if type_ else []
    labels += [AREA_LABELS.get(name, name) for name in areas]
    if priority:
        labels.append(f"priority:{priority}")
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


def tick_criteria(body, criteria):
    """Tick the criteria that are checked locally; nothing changes if the lists differ in size."""
    start = body.rfind(CRITERIA_HEADING)
    if start < 0:
        return body
    end = body.find("\n## ", start + len(CRITERIA_HEADING))
    end = len(body) if end < 0 else end
    boxes = list(re.finditer(r"^- \[([ xX])\]", body[start:end], re.M))
    if len(boxes) != len(criteria):
        return body
    section = list(body[start:end])
    for box, (done, _) in zip(boxes, criteria):
        if done:
            section[box.start(1)] = "x"
    return body[:start] + "".join(section) + body[end:]


def set_acceptance(body, accepted):
    return re.sub(rf"^- \[[ xX]\] {ACCEPTED}", f"- [{'x' if accepted else ' '}] {ACCEPTED}", body, flags=re.M)


def is_accepted_on(body):
    return bool(re.search(rf"^- \[[xX]\] {ACCEPTED}", body or "", re.M))


class Mirror:
    def __init__(self, root, prefix="ISSUE"):
        self.root = root
        self.prefix = prefix.upper()
        self.path = root / "backlog/github.json"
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
        # backlog/ is shared by every worktree: serialize agents so none takes the same number.
        with open(self.root / "backlog/.github.lock", "w") as handle:
            fcntl.flock(handle, fcntl.LOCK_EX)
            yield

    def number(self, ref):
        entry = self.read()["issues"].get(ref) if self.enabled() else None
        return entry.get("number") if entry else None

    # --- GitHub reads ------------------------------------------------------------

    def own_issues(self, repo):
        # Only issues opened by this account: anyone may open one on a public repository.
        return json.loads(gh("issue", "list", "-R", repo, "--author", "@me", "--state", "all",
                             "--limit", "1000", "--json", "number,title,body,state"))

    def find(self, repo, ref):
        # Recovers the number when a create succeeded without an answer.
        found = [i["number"] for i in self.own_issues(repo) if re.match(rf"{ref}(?!\d)", i["title"])]
        return min(found) if found else None

    def view(self, ref):
        number = self.number(ref)
        if not number:
            raise GitHubError(f"{ref} não está no mapa")
        return json.loads(gh("issue", "view", number, "-R", self.read()["repo"],
                             "--json", "title,body,state,labels,comments"))

    def record(self, ref):
        """The fields the workflow needs, read from the issue."""
        issue = self.view(ref)
        names = {l["name"] for l in issue["labels"]}
        closed = issue["state"] == "CLOSED"
        status = "Done" if closed else next((LABEL_STATUS[n] for n in sorted(names) if n in LABEL_STATUS), "Aberta")
        kind = next((n for n in sorted(names & TYPES)), "")
        return {"title": re.sub(rf"^{ref}:\s*", "", issue["title"]), "status": status,
                "type": "docs" if kind == "documentation" else kind,
                "accepted": closed and is_accepted_on(issue["body"])}

    # --- GitHub writes -----------------------------------------------------------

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
        return int(match[1])

    def new_issue(self, local_ids, title, description, labels, milestone):
        """Open a brand-new task directly on GitHub; its number continues the shared sequence."""
        with self.lock():
            data = self.read()
            repo = data["repo"]
            used = set(local_ids)
            used |= {int(m[1]) for ref in data["issues"] if (m := re.fullmatch(rf"{self.prefix}-(\d+)", ref))}
            used |= {int(m[1]) for i in self.own_issues(repo) if (m := re.match(rf"{self.prefix}-(\d+)", i["title"]))}
            ref = f"{self.prefix}-{max(used, default=0) + 1:03d}"
            number = self.create(repo, f"{ref}: {title}", compose(description, []), labels, milestone)
            data["issues"][ref] = {"number": number}
            self.write(data)
        return ref, number

    def edit(self, ref, status=None, comment=None, body=None):
        """Move the issue to a local status name; `Done` is only reached through accept()."""
        if comment:
            # Validate before writing anything, so a refused note leaves the issue untouched.
            check_publishable(comment)
        data = self.read()
        repo, number = data["repo"], data["issues"][ref]["number"]
        issue = self.view(ref)
        args = []
        names = {l["name"] for l in issue["labels"]}
        wanted = STATUS_LABELS.get(status) if status else None
        for name in sorted(names):
            if name.startswith("status:") and name != wanted:
                args += ["--remove-label", name]
        if wanted and wanted not in names:
            self.ensure_labels(repo, [wanted])
            args += ["--add-label", wanted]
        current = issue["body"].replace("\r\n", "\n")
        new_body = current if body is None else body
        reopen = issue["state"] == "CLOSED" and status != "Done"
        if reopen:
            new_body = set_acceptance(new_body, False)
        if new_body != current:
            args += ["--body-file", "-"]
        if args:
            gh("issue", "edit", number, "-R", repo, *args, body=new_body if "--body-file" in args else None)
        if reopen:
            gh("issue", "reopen", number, "-R", repo)
        if comment:
            self.comment(ref, comment)

    def comment(self, ref, text):
        check_publishable(text)
        number = self.number(ref)
        issue = self.view(ref)
        if not any(c["body"].strip() == text.strip() for c in issue["comments"]):
            gh("issue", "comment", number, "-R", self.read()["repo"], "--body-file", "-", body=text)

    def accept(self, ref, message):
        check_publishable(message)
        issue = self.view(ref)
        body = set_acceptance(issue["body"].replace("\r\n", "\n"), True)
        self.ensure_labels(self.read()["repo"], [STATUS_LABELS["Done"]])
        stale = [n for n in (l["name"] for l in issue["labels"]) if n.startswith("status:") and n != "status:done"]
        number, repo = self.number(ref), self.read()["repo"]
        gh("issue", "edit", number, "-R", repo, "--body-file", "-", "--add-label", STATUS_LABELS["Done"],
           *[a for n in stale for a in ("--remove-label", n)], body=body)
        gh("issue", "comment", number, "-R", repo, "--body-file", "-", body=f"Accepted: {message}")
        if issue["state"] == "OPEN":
            gh("issue", "close", number, "-R", repo, "--reason", "completed")

    def warn(self, message):
        print(f"AVISO GitHub: {message}", file=sys.stderr)
