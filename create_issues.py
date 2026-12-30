#!/usr/bin/env python3
"""Creates one GitHub issue for each roadmap item. Previews unless --create is given."""
import json, pathlib, re, subprocess, sys, time

paths = pathlib.Path(__file__).resolve().parent / "docs" / "paths"

LABELS = [
    ("path", "1d76db", "Roadmap item"),
    ("claimed", "fbca04", "Confirmed by the maintainer"),
    ("maintainer-only", "b60205", "Only the maintainer works on this"),
    ("roadmap-vote", "5319e7", "Roadmap item: add a 👍 to vote for it"),
    ("feature-request", "c5def5", "Request for a feature not on the roadmap"),
]

VOTE = """**Vote with a 👍 on this issue** if you need it. Please don't comment just to +1. It comes after 0.1.0, and [votes help set the order](https://github.com/{repo}/blob/HEAD/docs/paths/README.md#voting)."""

IDEA = """

This issue counts votes. It isn't a promise or something to claim: once it is scheduled, it gets a brief on the roadmap and an issue of its own, linked here."""


def gh(*args, stdin=None):
    done = subprocess.run(["gh", *args], input=stdin, capture_output=True, text=True)
    if done.returncode:
        raise SystemExit(f"gh {' '.join(args[:3])} failed: {done.stderr.strip()}")
    return done.stdout.strip()


def main():
    args = [a for a in sys.argv[1:] if a != "--create"]
    if len(args) != 1 or not re.fullmatch(r"[\w.-]+/[\w.-]+", args[0]):
        raise SystemExit("usage: create_issues.py OWNER/REPO [--create]")
    repo, create = args[0], "--create" in sys.argv
    items = json.loads((paths / "items.json").read_text())
    ideas = json.loads((paths / "votes.json").read_text())  # can be voted for, but have no brief yet
    for v in ideas:
        v.update(labels=["roadmap-vote"], needs=[])
    if not create:
        for i in items + ideas:
            print(f"{i['title']}  [{', '.join(i['labels'])}]  needs: {', '.join(i['needs']) or 'nothing'}")
        print(f"\n{len(items) + len(ideas)} issues. Nothing was created. Add --create to make them in {repo}.")
        return

    for name, color, text in LABELS:
        gh("label", "create", name, "-R", repo, "--color", color, "--description", text, "--force")
    found = {i["title"]: i["number"] for i in json.loads(gh("issue", "list", "-R", repo, "--state", "all", "--limit", "500", "--json", "number,title"))}
    number, new = {}, set()
    for i in items + ideas:  # every item is listed after what it needs, or gets its text in the second pass
        if i["title"] in found:
            number[i["id"]] = found[i["title"]]
            continue
        url = gh("issue", "create", "-R", repo, "--title", i["title"], "--body", "Being filled in.", *[x for l in i["labels"] for x in ("--label", l)])
        number[i["id"]] = int(url.rsplit("/", 1)[1])
        new.add(i["id"])
        print("created", url, flush=True)
        time.sleep(1)  # GitHub limits how fast issues can be made

    def fill(text):
        text = re.sub(r"\{\{issue:(\w+)\}\}", lambda m: f"[#{number[m[1]]}](https://github.com/{repo}/issues/{number[m[1]]})", text)
        return re.sub(r"\{\{ref:(\w+)\}\}", lambda m: f"#{number[m[1]]}", text)

    for f in paths.glob("*.md"):
        f.write_text(fill(f.read_text()))
    for i in items:
        needs = ", ".join(f"#{number[n]} ({n})" for n in i["needs"]) or "nothing"
        body = f"**Needs:** {needs}\n\n**Brief:** https://github.com/{repo}/blob/HEAD/docs/paths/{i['slug']}.md\n\nTo take this item, comment `claiming`. The [roadmap](https://github.com/{repo}/blob/HEAD/docs/paths/README.md#claiming) has the rules."
        if "roadmap-vote" in i["labels"]:
            body += "\n\n" + VOTE.format(repo=repo)
        gh("issue", "edit", str(number[i["id"]]), "-R", repo, "--body-file", "-", stdin=body)
        if i["id"] not in new:
            continue
        for n in i["needs"]:
            blocker = gh("api", f"repos/{repo}/issues/{number[n]}", "--jq", ".id")
            link = subprocess.run(["gh", "api", "-X", "POST", f"repos/{repo}/issues/{number[i['id']]}/dependencies/blocked_by", "-F", f"issue_id={blocker}"], capture_output=True, text=True)
            if link.returncode:
                print(f"couldn't mark {i['id']} as blocked by {n}. The issue text still says it.")
    for v in ideas:
        gh("issue", "edit", str(number[v["id"]]), "-R", repo, "--body-file", "-", stdin=v["text"] + "\n\n" + VOTE.format(repo=repo) + IDEA)
    print(f"\nDone: {len(new)} created, {len(items) + len(ideas) - len(new)} already there. Commit docs/paths.")


main()
