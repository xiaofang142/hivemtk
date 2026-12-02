
from __future__ import annotations

import ipaddress
import os
from urllib.parse import urlsplit

DEFAULT_ALLOWED_HOSTS = ("localhost", "127.0.0.1", "::1")
ALLOWED_HOSTS_ENV = "HIVEMTK_SCRIPT_ALLOWED_HOSTS"


def allowed_target_hosts(extra_env: str | None = None) -> set[str]:
    raw = os.environ.get(ALLOWED_HOSTS_ENV, "") if extra_env is None else extra_env
    return set(DEFAULT_ALLOWED_HOSTS) | {
        h.strip().lower().rstrip(".") for h in raw.split(",") if h.strip()
    }


def _host_in_allowlist(hostname: str, allowed: set[str]) -> bool:
    hostname = hostname.lower().rstrip(".")
    if hostname in allowed:
        return True
    try:
        addr = ipaddress.ip_address(hostname)
    except ValueError:
        return False
    for candidate in allowed:
        try:
            if addr == ipaddress.ip_address(candidate):
                return True
        except ValueError:
            continue
    return False


def check_target_url(url: str, *, allowed_hosts: set[str] | None = None,
                     allow_nonloopback_ip: bool = False) -> str:
    parts = urlsplit(url)
    if parts.scheme not in ("http", "https") or not parts.netloc \
            or parts.username or parts.password or parts.fragment:
        raise ValueError(f"非法目标 URL（仅 http(s)、禁 userinfo/fragment）: {url!r}")
    hostname = parts.hostname
    allowed = allowed_hosts if allowed_hosts is not None else allowed_target_hosts()
    if not hostname or not _host_in_allowlist(hostname, allowed):
        raise ValueError(f"目标 host 不在白名单: {hostname!r}")
    if allow_nonloopback_ip:
        return url
    try:
        addr = ipaddress.ip_address(hostname.lower().rstrip("."))
    except ValueError:
        return url
    if not addr.is_loopback:
        raise ValueError(f"禁止请求非回环 IP（私网/保留/链路本地一律拒绝）: {hostname!r}")
    return url
