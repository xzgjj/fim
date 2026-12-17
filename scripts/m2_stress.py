#!/usr/bin/env python3
"""M2 end-to-end stress driver for the real gateway -> conversation -> MySQL -> Kafka stack.

Uses only the Python standard library so it can run on Windows or inside WSL.
It registers two throwaway accounts, creates a single conversation, and sends
messages concurrently over the public REST API while recording latency and
failure statistics. Test accounts are unique per run so reruns do not collide.
"""

import argparse
import concurrent.futures
import json
import math
import os
import statistics
import sys
import time
import urllib.error
import urllib.request


def request_json(method, url, body=None, headers=None, timeout=15.0):
    data = None
    hdrs = dict(headers or {})
    if body is not None:
        data = json.dumps(body).encode("utf-8")
        hdrs["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, headers=hdrs, method=method)
    started = time.perf_counter()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read()
            elapsed_ms = (time.perf_counter() - started) * 1000.0
            return parse_envelope(raw, resp.status), elapsed_ms
    except urllib.error.HTTPError as exc:
        raw = exc.read()
        elapsed_ms = (time.perf_counter() - started) * 1000.0
        try:
            env = json.loads(raw.decode("utf-8"))
        except ValueError:
            env = {"code": -1, "message": raw[:200].decode("utf-8", "replace")}
        return {"httpStatus": exc.code, "code": env.get("code", -1), "message": env.get("message", ""), "data": env.get("data")}, elapsed_ms


def parse_envelope(raw, status):
    try:
        env = json.loads(raw.decode("utf-8"))
    except ValueError:
        return {"httpStatus": status, "code": -1, "message": raw[:200].decode("utf-8", "replace"), "data": None}
    return {
        "httpStatus": status,
        "code": env.get("code", -1),
        "message": env.get("message", ""),
        "data": env.get("data"),
    }


def must_ok(label, env):
    if env.get("code") != 0:
        raise RuntimeError(f"{label} failed: {json.dumps(env, ensure_ascii=False)}")
    return env.get("data")


def percentile(sorted_values, pct):
    if not sorted_values:
        return 0.0
    rank = max(0, min(len(sorted_values) - 1, math.ceil(pct / 100.0 * len(sorted_values)) - 1))
    return sorted_values[rank]


def setup_users(base, suffix, timeout):
    users = []
    for tag in ("a", "b"):
        account = f"m2s{suffix}{tag}"
        password = "Passw0rd123"
        reg = request_json(
            "POST",
            f"{base}/auth/register",
            {"account": account, "password": password, "nickname": f"Stress {tag}"},
            timeout=timeout,
        )[0]
        reg_data = must_ok(f"register {account}", reg)
        device = f"m2-dev-{tag}-{suffix}"
        login = request_json(
            "POST",
            f"{base}/auth/login",
            {"account": account, "password": password, "deviceId": device, "deviceName": "m2-stress"},
            {"X-Device-Id": device},
            timeout=timeout,
        )[0]
        login_data = must_ok(f"login {account}", login)
        users.append(
            {
                "account": account,
                "userId": int(reg_data["userId"]),
                "token": login_data["accessToken"],
                "device": device,
            }
        )
    return users


def send_one(base, user, conv_id, seq, timeout):
    headers = {"Authorization": "Bearer " + user["token"], "X-Device-Id": user["device"]}
    body = {
        "clientMsgId": f"m2-{conv_id}-{seq}",
        "msgType": 1,
        "content": {"text": f"stress message {seq}"},
    }
    env, elapsed_ms = request_json("POST", f"{base}/conversations/{conv_id}/messages", body, headers, timeout=timeout)
    ok = env.get("httpStatus") == 200 and env.get("code") == 0
    return ok, elapsed_ms, env, user["userId"]


def main():
    parser = argparse.ArgumentParser(description="M2 real-stack message send stress test")
    parser.add_argument("--base", default=os.environ.get("FIM_API_BASE", "http://172.22.62.151:8888/api/v1"))
    parser.add_argument("--messages", type=int, default=400)
    parser.add_argument("--concurrency", type=int, default=8)
    parser.add_argument("--warmup", type=int, default=10)
    parser.add_argument("--timeout", type=float, default=15.0)
    parser.add_argument("--report", default="")
    args = parser.parse_args()

    suffix = f"{int(time.time()) % 1000000}"
    users = setup_users(args.base, suffix, args.timeout)
    a, b = users
    hdr_a = {"Authorization": "Bearer " + a["token"], "X-Device-Id": a["device"]}
    create = request_json("POST", f"{args.base}/conversations/single", {"peerUserId": b["userId"]}, hdr_a, timeout=args.timeout)[0]
    conv = must_ok("create single conversation", create)
    conv_id = int(conv["conversationId"])

    for i in range(args.warmup):
        ok, _, env, _ = send_one(args.base, a, conv_id, f"warm-{i}", args.timeout)
        if not ok:
            raise RuntimeError(f"warmup send failed: {json.dumps(env, ensure_ascii=False)}")

    started = time.perf_counter()
    latencies = []
    failures = []
    ok_count = 0
    with concurrent.futures.ThreadPoolExecutor(max_workers=args.concurrency) as pool:
        futures = []
        for i in range(args.messages):
            user = a if i % 2 == 0 else b
            futures.append(pool.submit(send_one, args.base, user, conv_id, f"load-{i}", args.timeout))
        for fut in concurrent.futures.as_completed(futures):
            ok, elapsed_ms, env, uid = fut.result()
            latencies.append(elapsed_ms)
            if ok:
                ok_count += 1
            else:
                failures.append({"userId": uid, "code": env.get("code"), "httpStatus": env.get("httpStatus"), "message": env.get("message")})
    elapsed = time.perf_counter() - started

    # Poll outbox backlog indirectly via conversation metadata after a short settle window.
    time.sleep(1.5)
    conv_list = request_json("GET", f"{args.base}/conversations?limit=20", None, hdr_a, timeout=args.timeout)[0]
    last_seq = None
    if conv_list.get("code") == 0 and isinstance(conv_list.get("data"), dict):
        items = conv_list["data"].get("items") or conv_list["data"].get("conversations") or []
        for item in items:
            if int(item.get("id", 0)) == conv_id:
                last_seq = item.get("lastSeq")
                break

    ordered = sorted(latencies)
    report = {
        "base": args.base,
        "conversationId": conv_id,
        "users": {"a": a["account"], "b": b["account"]},
        "messages": args.messages,
        "warmup": args.warmup,
        "concurrency": args.concurrency,
        "succeeded": ok_count,
        "failed": len(failures),
        "failureSamples": failures[:10],
        "elapsedSeconds": round(elapsed, 3),
        "throughputMessagesPerSecond": round(ok_count / elapsed, 2) if elapsed > 0 else 0.0,
        "latencyMs": {
            "min": round(ordered[0], 2) if ordered else 0.0,
            "p50": round(percentile(ordered, 50), 2),
            "p95": round(percentile(ordered, 95), 2),
            "p99": round(percentile(ordered, 99), 2),
            "max": round(ordered[-1], 2) if ordered else 0.0,
        },
        "lastSeqObserved": last_seq,
    }
    print(json.dumps(report, ensure_ascii=False, indent=2))
    if args.report:
        with open(args.report, "w", encoding="utf-8") as fh:
            json.dump(report, fh, ensure_ascii=False, indent=2)
    if len(failures) > 0:
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())