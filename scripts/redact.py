
import pathlib
import re

_LABEL = (
    r"[A-Za-z0-9_.\-]{0,24}"
    r"(?:key|token|secret|passwd|password|pwd|credential|credentials|authorization|apikey|api_key|access_key)"
    r"[A-Za-z0-9_.\-]{0,24}"
)
_VALUE = r"[A-Za-z0-9\-._~+/]{18,}"
_PATTERN = re.compile("(" + _LABEL + r")(\s*[\"']?\s*[=:]\s*)([\"']?)(" + _VALUE + r")(\3)")


def scrub(text: str) -> str:
    def rep(m):
        val = m.group(4)
        return f"{m.group(1)}{m.group(2)}{m.group(3)}{val[:6]}[len {len(val)}]{m.group(5)}"

    return _PATTERN.sub(rep, text)


def scrub_file(path) -> None:
    p = pathlib.Path(path)
    p.write_text(scrub(p.read_text(encoding="utf-8", errors="replace")), encoding="utf-8")
