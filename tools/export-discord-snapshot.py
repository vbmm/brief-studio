#!/usr/bin/env python3
"""Export a short, dated snapshot from authorized Discord JSONL captures."""

import argparse
from datetime import datetime, timedelta, timezone
import json
import os
from pathlib import Path
import re
import sys
import tempfile


SCHEMA = "brief-studio/discord-snapshot/v1"
SNOWFLAKE = re.compile(r"[1-9][0-9]{16,19}", re.ASCII)
MAX_AGE = timedelta(hours=36)


def timestamp(raw):
    if not isinstance(raw, str) or len(raw) > 60:
        return None
    try:
        value = datetime.fromisoformat(raw.replace("Z", "+00:00"))
        return value.astimezone(timezone.utc) if value.tzinfo is not None else None
    except (ValueError, OverflowError):
        return None


def format_timestamp(stamp):
    return stamp.isoformat().replace("+00:00", "Z")


def excerpt(obj):
    fields = [obj.get("content")]
    for embed in (obj.get("embeds") or [])[:10]:
        if isinstance(embed, dict):
            fields.extend((embed.get("title"), embed.get("description")))
    for value in fields:
        if isinstance(value, str) and value.strip():
            # At most 800 UTF-8 bytes and 250 code points per message.
            text = " ".join(value.split())[:250]
            return text.encode("utf-8")[:800].decode("utf-8", "ignore")
    return ""


def approved_record(obj, now):
    ids = [obj.get(key) for key in ("guild_id", "channel_id", "message_id")]
    if any(not isinstance(value, str) or not SNOWFLAKE.fullmatch(value) or int(value) >= 1 << 64 for value in ids):
        return None
    url = "https://discord.com/channels/" + "/".join(ids)
    if obj.get("url") != url:
        return None
    posted = timestamp(obj.get("timestamp"))
    observed = timestamp(obj.get("stored_at"))
    if posted is None or observed is None or not now - MAX_AGE <= posted <= observed <= now:
        return None
    text = excerpt(obj)
    if not text:
        return None
    return observed, {"url": url, "publishedAt": format_timestamp(posted), "text": text}


def snapshot(paths, now):
    records = {}
    for path in paths:
        with path.open("rb") as source:
            for line in source:
                if len(line) > 256 << 10:
                    continue
                try:
                    obj = json.loads(line)
                    record = approved_record(obj, now) if isinstance(obj, dict) else None
                except (TypeError, ValueError, RecursionError):
                    continue
                if record is not None:
                    observed, message = record
                    previous = records.get(message["url"])
                    if previous is None or observed >= previous[0]:
                        records[message["url"]] = record
    if not records:
        raise ValueError("Aucun message récent avec une date de collecte et un permalien vérifiables.")
    entries = sorted(records.values(), key=lambda record: record[1]["publishedAt"], reverse=True)[:20]
    observed = max(record[0] for record in entries)
    payload = {"schema": SCHEMA, "observedAt": format_timestamp(observed), "messages": [record[1] for record in entries]}
    while True:
        result = json.dumps(payload, ensure_ascii=False, separators=(",", ":")).encode("utf-8") + b"\n"
        if len(result) <= 16 << 10:
            return result
        payload["messages"].pop()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", action="append", required=True, type=Path, help="capture JSONL locale, option répétable")
    parser.add_argument("--output", type=Path, required=True, help="instantané JSON pour Brief Studio")
    args = parser.parse_args()
    temporary = None
    try:
        if any(path.resolve() == args.output.resolve() for path in args.input):
            raise ValueError("Choisis un fichier de sortie distinct des captures.")
        data = snapshot(args.input, datetime.now(timezone.utc))
        with tempfile.NamedTemporaryFile(dir=args.output.parent, delete=False) as target:
            temporary = Path(target.name)
            target.write(data)
            target.flush()
            os.fsync(target.fileno())
        os.replace(temporary, args.output)
    except OSError:
        print("Impossible de lire une capture ou de créer l’instantané.", file=sys.stderr)
        return 1
    except ValueError as err:
        print(err, file=sys.stderr)
        return 1
    finally:
        if temporary is not None:
            temporary.unlink(missing_ok=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
