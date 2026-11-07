#!/usr/bin/env python3
"""
Download Hugging Face repos into HF_HOME for Alma's MLX speech engines,
reporting JSON progress lines on stdout:

    {"status": "downloading", "downloaded": <bytes>, "total": <bytes>, "speed": <bytes/s>}
    {"status": "success", "done": true}
    {"status": "error", "message": "...", "done": true, "error": true}

usage: download_repos.py <approx_total_bytes> <repo> [<repo> ...]
"""

import json
import os
import sys
import threading
import time

os.environ["HF_HUB_ENABLE_HF_TRANSFER"] = "0"
os.environ.setdefault("HF_HUB_DISABLE_PROGRESS_BARS", "1")


def report(msg):
    print(json.dumps(msg), flush=True)


def dir_size(path):
    total = 0
    for root, _dirs, files in os.walk(path):
        for f in files:
            fp = os.path.join(root, f)
            if os.path.islink(fp):
                continue
            try:
                total += os.path.getsize(fp)
            except OSError:
                pass
    return total


def pick_endpoint():
    if os.environ.get("HF_ENDPOINT"):
        return
    try:
        import urllib.request

        urllib.request.urlopen(urllib.request.Request("https://huggingface.co", method="HEAD"), timeout=5)
    except Exception:
        os.environ["HF_ENDPOINT"] = "https://hf-mirror.com"


def main():
    # A fractional size ("1556925644.8") must not stop the download.
    approx = int(float(sys.argv[1]))
    repos = sys.argv[2:]
    pick_endpoint()
    from huggingface_hub import HfApi, snapshot_download

    hub = os.path.join(os.environ["HF_HOME"], "hub")
    dirs = [os.path.join(hub, "models--" + r.replace("/", "--")) for r in repos]

    total = 0
    try:
        api = HfApi()
        for r in repos:
            info = api.repo_info(r, files_metadata=True)
            total += sum(s.size or 0 for s in info.siblings)
    except Exception:
        total = 0
    if total <= 0:
        total = approx

    done = threading.Event()

    def monitor():
        last, last_t = sum(dir_size(d) for d in dirs), time.time()
        while not done.wait(1.0):
            cur, now = sum(dir_size(d) for d in dirs), time.time()
            report({"status": "downloading", "downloaded": cur, "total": total, "speed": (cur - last) / max(now - last_t, 1e-3)})
            last, last_t = cur, now

    report({"status": "downloading", "downloaded": 0, "total": total, "speed": 0})
    threading.Thread(target=monitor, daemon=True).start()
    try:
        for r in repos:
            snapshot_download(repo_id=r)
    except Exception as e:  # noqa: BLE001
        done.set()
        report({"status": "error", "message": f"{type(e).__name__}: {e}", "done": True, "error": True})
        sys.exit(1)
    done.set()
    report({"status": "success", "downloaded": total, "total": total, "done": True})


if __name__ == "__main__":
    main()
