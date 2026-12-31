#!/usr/bin/env python3
"""verify-build-paths.py DIST_DIR VERSION — refuse release archives that name
the machine or the account that built them.

Vendored verbatim into a repository's scripts/ and called from its
`verify-release` recipe (check-org checks 10 and 22). A compiler writes the
absolute path of every source file into the binary unless told not to, and with
it the builder's account name and directory layout. Signing, notarization and
every other gate pass: 90 of 99 tools' current releases carried such paths when
they were first looked for (2026-12-24).

It reads every DIST_DIR/*-VERSION-*.zip and *-VERSION-*.tar.gz, each file inside,
byte by byte: what is judged is what users download. Refused is a path under

- this account's home directory ($HOME, as written and with links resolved),
- /Users/<account> or /home/<account>, for the account running this,
- the directory it runs in, for a checkout that lives outside the home.

A tar.gz also records an owner for each member, and tar fills in whoever runs
it; one that is not root:root (0:0) is refused.

Paths of other machines are not this check's business: a prebuilt library names
its own builder (/Users/runner/...), and nothing here can change that.
Limit: a file that is itself compressed inside the archive is not unpacked.

Nothing is extracted to disk. Anything that cannot be read is a refusal, and so
is finding no archive at all.
"""
import getpass
import os
import re
import sys
import tarfile
import zipfile
from pathlib import Path

FIX = """\
  Go:     go build -trimpath
  Swift:  strip -S on the executable, before it is signed
  C/C++:  -ffile-prefix-map=$(HOME)=~ in the C and C++ flags, then a clean build
  tar.gz: tar --uid 0 --gid 0 --uname root --gname root
  See CONVENTIONS.md, "Build paths in release archives"."""


def fail(message):
    print(f"verify-release: FAIL — {message}", file=sys.stderr)
    sys.exit(1)


def builder_roots():
    """The directories whose names must not ship, longest first."""
    home, account, here = os.environ.get("HOME", ""), getpass.getuser(), os.getcwd()
    roots = {f"/Users/{account}", f"/home/{account}", here, os.path.realpath(here)}
    if home:
        roots |= {home, os.path.realpath(home)}
    # "/" would match every path there is.
    return sorted({r.rstrip("/") for r in roots} - {""}, key=lambda r: (-len(r), r))


def members(path):
    """(name, bytes) of every regular file in the archive."""
    if path.name.endswith(".zip"):
        with zipfile.ZipFile(path) as z:
            for info in z.infolist():
                if not info.is_dir():
                    yield info.filename, z.read(info)
    else:
        with tarfile.open(path, "r:gz") as t:
            for info in t:
                if info.isfile():
                    yield info.name, t.extractfile(info).read()


def owners(path):
    """The owners a tar.gz records other than root:root, one string each."""
    if path.name.endswith(".zip"):
        return []
    with tarfile.open(path, "r:gz") as t:
        found = {(m.uid, m.gid, m.uname, m.gname) for m in t}
    return [f"{u}:{g} ({un}:{gn})" for u, g, un, gn in sorted(found - {(0, 0, "root", "root")})]


def main(argv):
    if len(argv) != 3 or not argv[2]:
        fail("usage: verify-build-paths.py DIST_DIR VERSION")
    dist, version = Path(argv[1]), argv[2]
    archives = sorted(
        p for p in (dist.iterdir() if dist.is_dir() else ())
        if f"-{version}-" in p.name and p.name.endswith((".zip", ".tar.gz"))
    )
    if not archives:
        fail(f"no release archive of {version} in {dist}/")

    roots = b"|".join(re.escape(os.fsencode(r)) for r in builder_roots())
    # The name must end where the root ends: /Users/ann is not /Users/anna.
    leak = re.compile(rb"(?:" + roots + rb")(?![A-Za-z0-9._-])[A-Za-z0-9_.@+~/-]*")

    bad = False
    for archive in archives:
        count = 0
        try:
            for name, data in members(archive):
                count += 1
                found = sorted(set(leak.findall(data)))
                if found:
                    bad = True
                    print(f"verify-release: FAIL — {archive}: {name} names the machine "
                          f"that built it ({len(found)} paths):", file=sys.stderr)
                    for p in found[:3]:
                        print(f"    {os.fsdecode(p)[:160]}", file=sys.stderr)
            who = owners(archive)
            if who:
                bad = True
                print(f"verify-release: FAIL — {archive} records the builder as owner "
                      f"({', '.join(who[:3])})", file=sys.stderr)
        except Exception as e:  # any unreadable archive is a refusal
            fail(f"cannot read {archive}: {e}")
        if count == 0:
            fail(f"{archive} holds no file")
    if bad:
        print(FIX, file=sys.stderr)
        sys.exit(1)
    print(f"verify-build-paths: OK ({len(archives)} archive(s) name neither this machine's paths nor its account)")


if __name__ == "__main__":
    main(sys.argv)
