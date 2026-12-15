#!/usr/bin/env python3
"""Preview and publish individually approved NEVERDARK campaign drafts."""
import argparse
import hashlib
import json
from pathlib import Path
import runpy
import shutil
import sys


def read_draft(path):
    raw = path.read_bytes()
    draft = json.loads(raw)
    caption = draft["caption"]
    photo = path.with_suffix(".png").read_bytes()
    if not 0 < len(caption) <= 1024 or not photo.startswith(b"\x89PNG\r\n\x1a\n") or len(photo) > 10_000_000:
        raise ValueError("Draft needs a Telegram-sized caption and PNG")
    digest = hashlib.sha256(hashlib.sha256(raw).digest() + photo).hexdigest()
    return caption, photo, digest


def publish(path, approved_digest, release):
    import fcntl

    caption, photo, digest = read_draft(path)
    if approved_digest != digest:
        raise ValueError("Draft changed. Preview the current caption and image for approval.")

    state_dir = release["ROOT"] / "telegram-campaign-state"
    state_dir.mkdir(mode=0o700, exist_ok=True)
    state_path = state_dir / (path.stem + ".json")
    write_state = release["write_json"]
    with state_path.with_suffix(".lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if state_path.exists():
            state = json.loads(state_path.read_text())
            if state.get("message_id"):
                print(f"Already published: https://t.me/neverdark_vpn/{state['message_id']}")
                return
            raise SystemExit("Previous delivery is unconfirmed. Check the channel before retrying.")
        chat_id = release["posting_permissions"]()
        write_state(state_path, {"digest": digest}, 0o600)
        try:
            result = release["telegram"]("sendPhoto", {"chat_id": chat_id, "caption": caption}, photo)
        except release["Rejected"]:
            state_path.unlink()
            raise
        message_id = result["message_id"]
        write_state(state_path, {"digest": digest, "message_id": message_id}, 0o600)
        print(f"Published: https://t.me/neverdark_vpn/{message_id}")


def drain(queue, release):
    failed = False
    for approval in sorted(queue.glob("*.approved")):
        try:
            publish(approval.with_suffix(".json"), approval.read_text().strip(), release)
            approval.unlink()
        except (OSError, ValueError, KeyError, SystemExit, release["Rejected"]):
            print(f"Campaign {approval.stem} needs attention. Check approval and delivery state.",
                  file=sys.stderr)
            failed = True
    return int(failed)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("draft", nargs="?", type=Path, help="JSON draft with a matching PNG")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--approve", metavar="DIGEST", help="publish the exact reviewed draft")
    mode.add_argument("--enqueue", metavar="DIGEST", help="queue the exact reviewed draft")
    mode.add_argument("--drain", action="store_true", help="publish drafts with queued approvals")
    args = parser.parse_args()
    if args.drain == (args.draft is not None):
        parser.error("Specify either a draft or --drain")
    if not (args.drain or args.approve is not None or args.enqueue is not None):
        caption, _, digest = read_draft(args.draft)
        print(f"{caption}\n\nApproval digest: {digest}")
        return 0
    import fcntl

    release = runpy.run_path(str(Path(__file__).with_name("telegram-release.py")))
    if args.approve is not None:
        publish(args.draft, args.approve, release)
        return 0
    queue = release["ROOT"] / "telegram-campaign-queue"
    queue.mkdir(mode=0o700, exist_ok=True)
    with (queue / ".lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if args.drain:
            return drain(queue, release)
        _, photo, digest = read_draft(args.draft)
        if args.enqueue != digest:
            parser.error("Draft changed. Preview the current caption and image for approval.")
        approval = queue / (args.draft.stem + ".approved")
        if approval.exists():
            parser.error("This campaign is already queued")
        shutil.copyfile(args.draft, approval.with_suffix(".json"))
        approval.with_suffix(".png").write_bytes(photo)
        temp = approval.with_suffix(".tmp")
        temp.write_text(digest + "\n")
        temp.replace(approval)
    print(f"Queued {args.draft.stem}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
