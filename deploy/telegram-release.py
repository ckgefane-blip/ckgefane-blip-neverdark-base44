#!/usr/bin/env python3
"""Announce published NEVERDARK Android releases on Telegram."""
import argparse
import fcntl
import json
import os
from pathlib import Path
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
import uuid

CHANNEL = "@neverdark_vpn"
SITE = "https://api.otsi.cc"
ROOT = Path.home() / "otsi-vpn"
MANIFEST = ROOT / "apk-release.json"
STATE = ROOT / "telegram-release-state.json"
QUEUE = ROOT / "telegram-release-queue"


def request_json(url, payload=None, photo=None):
    content_type = "application/json"
    data = json.dumps(payload).encode() if payload is not None else None
    if photo is not None:
        boundary = uuid.uuid4().hex
        content_type = f"multipart/form-data; boundary={boundary}"
        fields = [
            f'--{boundary}\r\nContent-Disposition: form-data; name="{name}"\r\n\r\n{value}\r\n'.encode()
            for name, value in payload.items()
        ]
        fields.append(
            f'--{boundary}\r\nContent-Disposition: form-data; name="photo"; filename="campaign.png"\r\n'
            'Content-Type: image/png\r\n\r\n'.encode()
        )
        data = b"".join(fields) + photo + f"\r\n--{boundary}--\r\n".encode()
    request = urllib.request.Request(url, data, {"Content-Type": content_type})
    with urllib.request.urlopen(request, timeout=25) as response:
        return json.load(response)


def telegram(method, payload, photo=None):
    token = os.environ.get("TELEGRAM_BOT_TOKEN")
    if not token:
        env_file = Path.home() / "private_vpn" / "neverdark.env"
        for line in env_file.read_text().splitlines():
            if line.startswith("TELEGRAM_BOT_TOKEN="):
                token = line.split("=", 1)[1].strip().strip("\"'")
                break
    if not token:
        raise SystemExit("TELEGRAM_BOT_TOKEN is missing")
    try:
        result = request_json(f"https://api.telegram.org/bot{token}/{method}", payload, photo)
    except urllib.error.HTTPError as error:
        if error.code in (400, 401, 403, 429):
            raise Rejected(f"Telegram rejected {method} (HTTP {error.code})") from None
        raise SystemExit(f"Telegram {method} delivery unconfirmed (HTTP {error.code})") from None
    except (OSError, ValueError):
        raise SystemExit(f"Telegram {method} delivery unconfirmed") from None
    if result.get("ok") is not True:
        raise SystemExit(f"Telegram {method} delivery unconfirmed")
    return result["result"]


class Rejected(Exception):
    pass


def write_json(path, value, mode):
    temp = path.with_name(path.name + ".tmp")
    with open(temp, "w", encoding="utf-8") as handle:
        os.fchmod(handle.fileno(), mode)
        json.dump(value, handle, ensure_ascii=False)
        handle.write("\n")
        handle.flush()
        os.fsync(handle.fileno())
    temp.replace(path)
    directory = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(directory)
    finally:
        os.close(directory)


def load_release(path):
    release = json.loads(path.read_text(encoding="utf-8-sig"))
    url = urllib.parse.urlsplit(release["apkUrl"])
    if (url.scheme != "https" or url.netloc != "otsi.cc"
            or not url.path.startswith("/downloads/neverdark-vpn/")
            or not url.path.endswith(".apk")
            or type(release["build"]) is not int or release["build"] < 1
            or not isinstance(release["version"], str) or not release["version"].strip()
            or not isinstance(release.get("releaseNotes", []), list)
            or not all(isinstance(note, str) for note in release.get("releaseNotes", []))):
        raise SystemExit("Invalid NEVERDARK release manifest")
    return release


def check_apk(url):
    request = urllib.request.Request(url, headers={"Range": "bytes=0-3"})
    with urllib.request.urlopen(request, timeout=25) as response:
        if response.read(4) != b"PK\x03\x04":
            raise SystemExit("Published APK is unavailable")


def check_live(release, allow_newer=False):
    request = urllib.request.Request(
        f"{SITE}/apk-meta?release_check={release['build']}",
        headers={"Cache-Control": "no-cache"},
    )
    with urllib.request.urlopen(request, timeout=25) as response:
        live = json.load(response)
    newer = allow_newer and type(live.get("build")) is int and live["build"] > release["build"]
    if not newer and (live.get("build"), live.get("version")) != (
        release["build"], release["version"]
    ):
        raise SystemExit("Waiting for public release metadata to match the manifest")
    check_apk(release["apkUrl"])


def posting_permissions():
    bot = telegram("getMe", {})["id"]
    chat = telegram("getChat", {"chat_id": CHANNEL})
    if chat.get("type") != "channel" or "@" + chat.get("username", "").lower() != CHANNEL:
        raise SystemExit("Telegram account did not resolve to the expected release channel")
    member = telegram("getChatMember", {"chat_id": chat["id"], "user_id": bot})
    if member["status"] != "creator" and not (
        member["status"] == "administrator" and member.get("can_post_messages")
    ):
        raise SystemExit("The existing Telegram bot needs Post Messages permission in " + CHANNEL)
    return chat["id"]


def announce(release, state):
    build = release["build"]
    if build <= state["last_build"]:
        return
    if state.get("pending"):
        raise SystemExit(f"Confirm Telegram delivery for build {state['pending']} before retrying")
    check_live(release, allow_newer=True)
    chat_id = posting_permissions()
    title = f"NEVERDARK VPN {release['version']} (build {build}) is available"
    notes = "\n".join(f"• {note}" for note in release.get("releaseNotes", []))
    message = (title + "\n\n" + notes).strip()
    if len(message) > 3500:
        message = message[:3499] + "…"
    write_json(STATE, {**state, "pending": build}, 0o600)
    try:
        result = telegram("sendMessage", {
            "chat_id": chat_id, "text": message,
            "reply_markup": {"inline_keyboard": [
                [{"text": "Download Android APK", "url": release["apkUrl"]}],
                [{"text": "All download options", "url": SITE + "/"}],
            ]},
        })
    except Rejected:
        write_json(STATE, state, 0o600)
        raise
    write_json(STATE, {"last_build": build, "message_id": result["message_id"]}, 0o600)
    print(f"Announcement for build {build} posted as Telegram message {result['message_id']}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_mutually_exclusive_group()
    modes.add_argument("--verify", action="store_true")
    modes.add_argument("--baseline", type=int, metavar="BUILD")
    modes.add_argument("--publish", type=Path, metavar="MANIFEST")
    modes.add_argument("--confirm-message", type=int, metavar="MESSAGE_ID")
    modes.add_argument("--confirm-absent", action="store_true")
    args = parser.parse_args()

    if args.publish:
        publish(args.publish)
        return

    with open(ROOT / "telegram-release.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        release = load_release(MANIFEST)
        if args.verify:
            check_live(release)
            print(f"Build {release['build']} is live. Bot can post to {CHANNEL} ({posting_permissions()}).")
            return
        if args.baseline is not None:
            if STATE.exists() or release["build"] != args.baseline:
                raise SystemExit("Baseline requires an uninitialized state and the current build")
            check_live(release)
            write_json(STATE, {"last_build": args.baseline}, 0o600)
            return

        state = json.loads(STATE.read_text())
        if args.confirm_message is not None or args.confirm_absent:
            pending = state.pop("pending", None)
            if pending is None:
                raise SystemExit("No uncertain Telegram delivery to reconcile")
            if args.confirm_message is not None:
                state = {"last_build": pending, "message_id": args.confirm_message}
            write_json(STATE, state, 0o600)
            return

        with open(ROOT / "apk-publish.lock", "a") as publish_lock:
            fcntl.flock(publish_lock, fcntl.LOCK_EX)
            release = load_release(MANIFEST)
            releases = {release["build"]: release}
            for path in QUEUE.glob("*.json"):
                queued = load_release(path)
                if queued["build"] < release["build"]:
                    releases[queued["build"]] = queued

        for build, queued in sorted(releases.items()):
            announce(queued, state)
            state = json.loads(STATE.read_text())


def publish(path):
    candidate = load_release(path)
    check_apk(candidate["apkUrl"])
    with open(ROOT / "apk-publish.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        current = load_release(MANIFEST)
        if candidate["build"] <= current["build"]:
            raise SystemExit("Release build must increase")
        QUEUE.mkdir(exist_ok=True)
        write_json(QUEUE / f"{current['build']}.json", current, 0o600)
        write_json(MANIFEST, candidate, 0o644)
    print(f"Build {candidate['build']} published", flush=True)
    try:
        with open(ROOT / "telegram-release.log", "ab") as log:
            subprocess.Popen([sys.executable, str(Path(__file__).resolve())],
                             stdin=subprocess.DEVNULL, stdout=log, stderr=log,
                             start_new_session=True)
    except OSError:
        print("Telegram worker could not start immediately. Cron will retry.", file=sys.stderr)


if __name__ == "__main__":
    try:
        main()
    except Rejected as error:
        raise SystemExit(str(error)) from None
