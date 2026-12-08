#!/usr/bin/env python3
"""下行投递器：按桥接协议把 outbox 里的 AI 回复真正投出去。

协议是三段式，缺一段都不算发出（这不是可选项，是服务端的乐观锁设计）：
  1. GET  /api/channelbus/outbox   → 认领（pending/inflight 超时 → inflight，
                                     写 claimed_at、push_attempts+1，租期 30 秒）
  2. POST /api/channelbus/outbox/commit → 提交（inflight → committing）
     ※ 这一步不能省：AckOutboundClaim 明确拒绝「inflight 直接 ack delivered」，
       只接受 committing（或 inflight 报 failed）。跳过它必然全是 stale_claim。
  3. POST /api/channelbus/gateway (action=ack) → 终态（committing → delivered）

两种模式（用户明确要求区分）：
  api      微信 / QQ：没有公开的"给个人发消息"接口，用本脚本模拟客户端消费，
           走完整三段协议完成回执，验证服务端链路。
  browser  抖音 / 小红书：真实下发必须在已登录的浏览器页面里操作 DOM
           （输入框注入 + 点发送），由浏览器扩展执行；本脚本负责拉取、
           校验、提交，并输出待发送清单供浏览器侧执行，绝不伪造 delivered。
"""
import argparse
import io
import json
import sys
import urllib.error
import urllib.request

# 远端 Python 的 stdout 默认 ASCII，中文提示会抛 UnicodeEncodeError 打断整批
sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding="utf-8", errors="replace")
sys.stderr = io.TextIOWrapper(sys.stderr.buffer, encoding="utf-8", errors="replace")

PROTOCOL = 4


def call(base, path, code, payload=None, timeout=20):
    url = base + path
    data = json.dumps(payload, ensure_ascii=False).encode("utf-8") if payload is not None else None
    req = urllib.request.Request(url, data=data, headers={"X-Channel-Identify-Code": code})
    if data is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return resp.status, resp.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode("utf-8", "replace")


def claim(base, channel, account, code):
    q = f"?channel={channel}&account_id={account}&delivery_protocol={PROTOCOL}"
    status, body = call(base, "/api/channelbus/outbox" + q, code)
    if status != 200:
        print(f"认领失败 HTTP {status}: {body[:200]}")
        return []
    try:
        return json.loads(body).get("messages") or []
    except json.JSONDecodeError:
        print(f"认领返回非 JSON: {body[:200]}")
        return []


def commit(base, channel, account, code, msg):
    """inflight → committing。返回 True 才算这一步拿到发送权。"""
    q = f"?channel={channel}&account_id={account}"
    payload = {
        "v": PROTOCOL,
        "tenant_id": msg.get("tenant_id"),
        "platform": msg.get("platform"),
        "account_id": msg.get("account_id"),
        "msg_id": msg["msg_id"],
        "conversation_id": msg.get("conversation_id"),
        "claimed_at": msg.get("claimed_at"),
        "push_attempts": msg.get("push_attempts"),
    }
    status, body = call(base, "/api/channelbus/outbox/commit" + q, code, payload)
    if status != 200:
        return False, f"commit HTTP {status}: {body[:160]}"
    # 响应包了一层统一信封：{"code":0,"data":{"granted":true}}；
    # 直接读顶层 granted 会恒为 False，把成功的提交判成未授权。
    try:
        parsed = json.loads(body)
    except json.JSONDecodeError:
        return False, f"commit 返回非 JSON: {body[:160]}"
    node = parsed.get("data") if isinstance(parsed.get("data"), dict) else parsed
    ok = bool(node.get("granted"))
    return ok, "" if ok else f"commit 未授权: {body[:160]}"


def ack(base, channel, account, code, msgs, result):
    q = f"?channel={channel}&account_id={account}"
    items = [{
        "tenant_id": m.get("tenant_id"),
        "platform": m.get("platform"),
        "account_id": m.get("account_id"),
        "msg_id": m["msg_id"],
        "conversation_id": m.get("conversation_id"),
        "status": result,
        "claimed_at": m.get("claimed_at"),
        "push_attempts": m.get("push_attempts"),
    } for m in msgs]
    payload = {
        "action": "ack",
        "v": PROTOCOL,
        "schema_version": "hivemtk.channel.v1",
        "channel": channel,
        "account_id": account,
        "items": items,
    }
    return call(base, "/api/channelbus/gateway" + q, code, payload)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--channel", required=True)
    ap.add_argument("--account-id", required=True)
    ap.add_argument("--code", required=True)
    ap.add_argument("--base", default="http://127.0.0.1:8204")
    ap.add_argument("--mode", choices=["api", "browser", "dry_run"], default="api")
    ap.add_argument("--limit", type=int, default=20)
    ap.add_argument("--manifest", default="", help="browser 模式输出待发清单的路径")
    args = ap.parse_args()

    msgs = claim(args.base, args.channel, args.account_id, args.code)
    # 空正文是回复占位行：投出去客户会收到空消息，必须跳过。
    real = [m for m in msgs
            if (m.get("msg_id") or "").strip() and (m.get("content") or "").strip()]
    print(f"[{args.channel}/{args.account_id}] 认领={len(msgs)} 可发={len(real)} 模式={args.mode}")
    if not real:
        print("没有可投递的消息")
        return 0

    batch = real[: args.limit]

    if args.mode == "dry_run":
        for m in batch[:5]:
            body = (m.get("content") or "").replace("\n", " ⏎ ")
            print(f"  · {m['msg_id'][:30]} conv={(m.get('conversation_id') or '')[:24]} {body[:70]}")
        print(f"[dry-run] 未提交、未回执（共 {len(batch)} 条）")
        return 0

    if args.mode == "browser":
        # 真实下发：把待发清单交给浏览器侧执行 DOM 发送。
        # 此模式不 commit、不回执 —— 没真发出去就标 delivered 是数据造假。
        out = args.manifest or f"/tmp/browser_manifest_{args.channel}_{args.account_id}.json"
        with open(out, "w", encoding="utf-8") as f:
            json.dump([{
                "msg_id": m["msg_id"],
                "conversation_id": m.get("conversation_id"),
                "receiver_id": m.get("receiver_id"),
                "content": m.get("content"),
            } for m in batch], f, ensure_ascii=False, indent=2)
        print(f"已输出待发清单 {out}（{len(batch)} 条）；提交与回执须在发送成功后进行")
        return 0

    # api 模式：逐条 提交 → 回执，避免批内某条失败拖累整批。
    done, failed = [], []
    for m in batch:
        ok, why = commit(args.base, args.channel, args.account_id, args.code, m)
        if not ok:
            failed.append((m["msg_id"], why))
            continue
        status, body = ack(args.base, args.channel, args.account_id, args.code, [m], "delivered")
        node = {}
        if status == 200:
            try:
                parsed = json.loads(body)
            except json.JSONDecodeError:
                parsed = {}
            node = parsed.get("data") if isinstance(parsed.get("data"), dict) else parsed
        # 真正的成功判据是「这条被计入 acked」，不是 HTTP 200：
        # HTTP 200 但 stale_claim 也算 200，那是没发出去。
        if node.get("acked_items_count", 0) >= 1 or node.get("affected_count", 0) >= 1:
            done.append(m["msg_id"])
        else:
            failed.append((m["msg_id"], f"ack 未生效: {body[:140]}"))

    print(f"已投递 {len(done)} 条，失败 {len(failed)} 条")
    for mid, why in failed[:3]:
        print(f"  ! {mid[:30]} {why}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
