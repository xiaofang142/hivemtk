
import pathlib
import subprocess
import sys

from path_guard import safe_resolve
from redact import scrub

REPO_ROOT = pathlib.Path(__file__).resolve().parent.parent


class _Tee:
    def __init__(self, stream, fh):
        self.stream, self.fh = stream, fh

    def write(self, text):
        n = self.stream.write(text)
        if not self.fh.closed:
            self.fh.write(scrub(text))
            self.fh.flush()
        return n

    def flush(self):
        self.stream.flush()
        if not self.fh.closed:
            self.fh.flush()

    def isatty(self):
        return self.stream.isatty()

    def __getattr__(self, name):
        return getattr(self.stream, name)


def tee_to(path) -> None:
    p = safe_resolve(path, REPO_ROOT, allow_absolute=True)
    p.parent.mkdir(parents=True, exist_ok=True)
    fh = open(p, "w", encoding="utf-8")
    sys.stdout = _Tee(sys.stdout, fh)
    sys.stderr = _Tee(sys.stderr, fh)


def identity(root, *, label: str = "基线字节", extra: str = "", overlay=None) -> str:

    def git(*args: str) -> str:
        try:
            out = subprocess.run(("git", "-C", str(root), *args), capture_output=True,
                                 text=True, timeout=60)
        except (OSError, subprocess.SubprocessError):
            return ""
        return out.stdout.strip() if out.returncode == 0 else ""

    sha = git("rev-parse", "--short", "HEAD")
    if not sha:
        line = f"{label}：{root} 查无 HEAD（非 git 树 ⇒ 本轮读数只能按目录名认）{extra}"
    else:
        dirty = len([ln for ln in git("status", "--porcelain").splitlines() if ln.strip()])
        seg = ""
        if overlay is not None:
            paths = [str(p) for p in overlay]
            if not paths:
                seg = "｜装架不覆盖来树字节 ⇒ 本轮读数＝克隆 HEAD 那一笔"
            else:
                try:
                    r = subprocess.run(("git", "-C", str(root), "status", "--porcelain", "--", *paths),
                                       capture_output=True, text=True, timeout=60)
                except (OSError, subprocess.SubprocessError):
                    r = None
                if r is None or r.returncode != 0:
                    seg = f"｜装架覆盖来树 {len(paths)} 份（未入库份数查不到，按含改动对待）"
                else:
                    n = len([ln for ln in r.stdout.splitlines() if ln.strip()])
                    tail = (f"其中 {n} 份未入库，计入本轮读数" if n
                            else "全部与 HEAD 同字节 ⇒ 本轮读数＝HEAD")
                    seg = f"｜装架覆盖来树 {len(paths)} 份（{tail}）"
        line = f"{label}：`{sha}`｜未入库字节 {dirty} 处{seg}{extra}"
    print(line)
    return line
