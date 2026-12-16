# The DynamoDB engine's admin, run with python3 inside the amazon/dynamodb-local
# container (Amazon Linux ships python3 with sqlite3). dynamodb.go embeds it.
#
#   wait                prints ready, starting, or unsuitable: why
#   list                prints the access keys with a database, one a line
#   create NAME [FROM]  prints created or exists
#   drop NAME
#
# DynamoDB Local keeps one SQLite file per access key and region,
# <dbPath>/<key>_<region>.db. It opens a key's file on its first request and
# holds it open until it exits, writes without a busy timeout (a writer that
# meets another process's lock fails), and reads tables from SQLite on every
# request. So this script never locks the base's file (copies read it
# optimistically and check SQLite's change counter), never unlinks a file the
# server holds (it empties it through the API and marks it dropped), and
# fills a held file only through SQLite.
import json
import os
import re
import shutil
import sqlite3
import sys
import time
import urllib.error
import urllib.request

FILE = re.compile(r"^([A-Za-z0-9]+)_([A-Za-z0-9-]+)\.db$")
KEY = re.compile(r"^[A-Za-z0-9]+$")
DROPPED = ".displacer-dropped-"
COPYING = ".displacer-copy-"
REGION = "us-east-1"


class Fail(Exception):
    pass


class Unsuitable(Fail):
    pass


def server():
    """The DynamoDB Local process: its pid, port and absolute dbPath."""
    for pid in os.listdir("/proc"):
        if not pid.isdigit():
            continue
        try:
            with open("/proc/%s/cmdline" % pid, "rb") as f:
                args = [a.decode() for a in f.read().split(b"\0") if a]
        except OSError:
            continue
        if not any(a.endswith("DynamoDBLocal.jar") for a in args):
            continue
        low = [a.lower() for a in args]
        if "-inmemory" in low:
            raise Unsuitable("DynamoDB Local runs -inMemory: worktrees need its databases on disk, so run it with -dbPath instead")
        if "-shareddb" in low:
            raise Unsuitable("DynamoDB Local runs -sharedDb, which keeps every access key in one database: drop -sharedDb so each worktree's key gets its own")
        # The service's client port, as displacer knows it; the process's
        # own -port when displacer didn't say.
        port, path = int(os.environ.get("DISPLACER_PORT") or 0), "."
        for i, a in enumerate(low[:-1]):
            if a == "-port" and not port:
                port = int(args[i + 1])
            elif a == "-dbpath":
                path = args[i + 1]
        port = port or 8000
        cwd = os.readlink("/proc/%s/cwd" % pid)
        return pid, port, os.path.realpath(os.path.join(cwd, path))
    return None


def must_server():
    s = server()
    if s is None:
        raise Fail("no DynamoDB Local process (DynamoDBLocal.jar) in the container")
    return s


def held(pid):
    """The files the server holds open, as /proc shows them."""
    out = set()
    fds = "/proc/%s/fd" % pid
    for fd in os.listdir(fds):
        try:
            out.add(os.readlink(os.path.join(fds, fd)))
        except OSError:
            pass
    return out


def stores(path):
    """Each access key's region files: {key: {region: file}}."""
    out = {}
    for f in os.listdir(path):
        m = FILE.match(f)
        if m:
            out.setdefault(m.group(1), {})[m.group(2)] = os.path.join(path, f)
    return out


def dropped(path):
    return {f[len(DROPPED):] for f in os.listdir(path) if f.startswith(DROPPED)}


def rm(p):
    try:
        os.remove(p)
    except FileNotFoundError:
        pass


def tidy(pid, path):
    """Removes the files of dropped keys the server no longer holds (it
    restarted), and copies a failed run left behind."""
    open_ = held(pid)
    all_ = stores(path)
    for key in dropped(path):
        files = all_.get(key, {}).values()
        if not any(f in open_ for f in files):
            for f in files:
                rm(f)
            rm(os.path.join(path, DROPPED + key))
    for f in os.listdir(path):
        if f.startswith(COPYING):
            rm(os.path.join(path, f))


def call(port, key, region, target, body):
    req = urllib.request.Request(
        "http://127.0.0.1:%d/" % port,
        data=json.dumps(body).encode(),
        headers={
            "X-Amz-Target": "DynamoDB_20120810." + target,
            "Content-Type": "application/x-amz-json-1.0",
            # DynamoDB Local reads the key and region from the credential
            # scope and checks no signature.
            "Authorization": "AWS4-HMAC-SHA256 Credential=%s/20260101/%s/dynamodb/aws4_request, SignedHeaders=host, Signature=0" % (key, region),
        },
    )
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            return json.load(r)
    except urllib.error.HTTPError as e:
        raise Fail("%s as %s in %s: %s" % (target, key, region, e.read()[:300].decode(errors="replace")))


def empty(port, key, region):
    """Deletes every table key has in region, through the server."""
    while True:
        names = call(port, key, region, "ListTables", {}).get("TableNames", [])
        if not names:
            return
        for n in names:
            call(port, key, region, "DeleteTable", {"TableName": n})


def counter(f):
    """SQLite's file change counter, which every commit to a rollback-journal
    database changes, and whether the file is in WAL mode."""
    with open(f, "rb") as h:
        head = h.read(100)
    if len(head) < 100:
        return None, False
    return head[24:28], head[18] == 2


def busy(f):
    return os.path.exists(f + "-journal") or os.path.exists(f + "-wal")


def snapshot(src, dst):
    """Copies src to dst without taking any SQLite lock, retrying until a
    copy saw no write: no journal before or after, and the same change
    counter. A lock would make the server's own writes fail."""
    for attempt in range(100):
        if attempt:
            time.sleep(min(0.02 * attempt, 0.5))
        c1, wal = counter(src)
        if wal:
            raise Fail("%s is in WAL mode, which DynamoDB Local doesn't use" % src)
        if c1 is None or busy(src):
            continue
        shutil.copyfile(src, dst)
        if busy(src) or counter(src)[0] != c1:
            continue
        db = sqlite3.connect(dst)
        try:
            ok = db.execute("PRAGMA quick_check").fetchone()[0] == "ok"
        finally:
            db.close()
        if ok:
            return
    rm(dst)
    raise Fail("%s kept changing: found no quiet moment to copy it in" % src)


def fill(src, dst):
    """Writes database src into dst, a file the server holds open, through
    SQLite, so the server's connection sees it."""
    s, d = sqlite3.connect(src), sqlite3.connect(dst, timeout=30)
    try:
        s.backup(d)
    finally:
        s.close()
        d.close()


def create(name, frm):
    pid, port, path = must_server()
    tidy(pid, path)
    all_ = stores(path)
    marker = os.path.join(path, DROPPED + name)
    was_dropped = os.path.exists(marker)
    if name in all_ and not was_dropped:
        return "exists"
    open_ = held(pid)
    for f in open_:
        if f.startswith(os.path.join(path, name + "_")) and f.endswith(".db (deleted)"):
            raise Fail("DynamoDB Local still holds a deleted database of %s open; restart it to make %s again" % (name, name))
    src = all_.get(frm, {}) if frm else {}
    if frm and frm in dropped(path):
        src = {}
    for region, f in sorted(src.items()):
        tmp = os.path.join(path, COPYING + os.path.basename(f))
        snapshot(f, tmp)
        dst = os.path.join(path, "%s_%s.db" % (name, region))
        if dst in open_:
            fill(tmp, dst)
            rm(tmp)
        else:
            os.link(tmp, dst)
            rm(tmp)
    if not src and not was_dropped:
        # The server makes a key's database on its first request.
        call(port, name, REGION, "ListTables", {})
        if name not in stores(path):
            raise Fail("DynamoDB Local made no database for %s" % name)
    rm(marker)
    return "created" if src or not frm else "created empty"


def drop(name):
    pid, port, path = must_server()
    open_ = held(pid)
    files = stores(path).get(name, {})
    keep = False
    for region, f in sorted(files.items()):
        if f in open_:
            empty(port, name, region)
            keep = True
        else:
            rm(f)
    marker = os.path.join(path, DROPPED + name)
    if keep:
        with open(marker, "w"):
            pass
    else:
        rm(marker)


def main(argv):
    cmd = argv[0]
    if cmd == "wait":
        try:
            s = server()
        except Unsuitable as e:
            return "unsuitable: %s" % e
        if s is None:
            return "starting"
        if not os.path.isdir(s[2]):
            return "unsuitable: DynamoDB Local's -dbPath %s is not a directory" % s[2]
        try:
            call(s[1], "-", REGION, "ListTables", {})
        except Fail:
            return "ready"  # it refused the key: it is answering
        except OSError:
            return "starting"
        return "ready"
    if cmd == "list":
        pid, _, path = must_server()
        tidy(pid, path)
        gone = dropped(path)
        return "\n".join(sorted(k for k in stores(path) if k not in gone))
    for k in argv[1:]:
        if not KEY.match(k):
            raise Fail("%r is not an access key DynamoDB Local takes: letters and digits only" % k)
    if cmd == "create":
        return create(argv[1], argv[2] if len(argv) > 2 else "")
    if cmd == "drop":
        drop(argv[1])
        return ""
    raise Fail("unknown command %s" % cmd)


if __name__ == "__main__":
    try:
        print(main(sys.argv[1:]))
    except Fail as e:
        sys.stderr.write("%s\n" % e)
        sys.exit(1)
