
from __future__ import annotations

import os
from pathlib import Path


def safe_resolve(path, root, *, allow_absolute: bool = False) -> Path:
    root_real = os.path.realpath(os.fspath(root))
    name = os.fspath(path)
    if not name:
        raise ValueError("路径不能为空")
    if not allow_absolute and os.path.isabs(name):
        raise ValueError(f"禁止绝对路径: {name!r}")
    parts = name.replace("\\", "/").split("/")
    if ".." in parts:
        raise ValueError(f"禁止路径穿越（..）: {name!r}")
    resolved = os.path.realpath(os.path.join(root_real, name) if not os.path.isabs(name) else name)
    if resolved == root_real or os.path.commonpath([root_real, resolved]) != root_real:
        raise ValueError(f"路径越出允许目录 {root_real!r}: {name!r}")
    return Path(resolved)


def safe_open(path, mode="r", *, root, allow_absolute: bool = False, **kwargs):
    return open(safe_resolve(path, root, allow_absolute=allow_absolute), mode, **kwargs)
