"""Compare one no-jitter preview JSON array with saved events.instances pages.
Use a single recurring timed event and exactly the same finite UTC window.
Only the dateTime field is read. No account or network access is needed.
"""
from datetime import datetime, timezone
from pathlib import Path
import json
import sys

def instant(value):
    value = datetime.fromisoformat(value.replace("Z","+00:00"))
    if value.tzinfo is None:
        raise ValueError("UTC offset required")
    return value.astimezone(timezone.utc)

def compare(rows, pages):
    if not pages or pages[-1].get("nextPageToken"):
        raise ValueError("missing instances page")
    if any(row["Next"] != row["Nominal"] for row in rows):
        raise ValueError("disable jitter before comparison")
    local = sorted(instant(row["Nominal"]) for row in rows)
    remote = sorted(instant(event["start"]["dateTime"])
                    for page in pages for event in page["items"]
                    if event.get("status") != "cancelled")
    if not local and not remote:
        raise ValueError("empty comparison")
    if local != remote:
        raise ValueError(f"Temporal {local} differs from Calendar {remote}")
    print(f"{len(local)} matching instants")

if __name__ == "__main__":
    rows, *pages = [json.loads(Path(p).read_text()) for p in sys.argv[1:]]
    compare(rows,pages)
