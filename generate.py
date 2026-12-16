"""Run with Python 3.9+ on Linux. Generate 2026 daily HH:MM:00 cases from IANA zone1970.tab."""
from datetime import datetime, timezone
from zoneinfo import ZoneInfo
from pathlib import Path
import sys, os

year = int(sys.argv[1]) if len(sys.argv)>1 else 2026
start, end = [int(datetime(y,1,1,tzinfo=timezone.utc).timestamp()) for y in (year,year+1)]
zones = sorted({s.split()[2] for s in Path(os.getenv("ZONE_TAB", "/usr/share/zoneinfo/zone1970.tab")).read_text().splitlines() if s and not s.startswith('#')})
for name in zones:
    z = ZoneInfo(name)
    def local(t):
        return datetime.fromtimestamp(t,z)
    prev = local(start-1).utcoffset()
    for b in range(start, end+21600, 21600):
        if local(b).utcoffset() == prev:
            continue
        lo, hi = b-21600,b
        while lo+1<hi:
            mid=(lo+hi)//2
            if local(mid).utcoffset()==prev:
                lo=mid
            else:
                hi=mid
        prev=local(hi).utcoffset()
        if not start<=hi<end:
            continue
        # Enumerate UTC minutes across the transition, including both copies of a fold.
        # Daily HH:MM schedules also need the next day as a witness for gaps.
        begin=hi-3*3600
        grid={}
        for t in range(begin,hi+30*3600,60):
            d=local(t)
            assert d.second==0
            grid.setdefault((d.hour,d.minute),[]).append(t)
        assert len(grid)==1440
        for (h,m),instants in sorted(grid.items()):
            if m%15: continue
            within=[t for t in instants if t<hi+3*3600]
            print(name,hi,h,m,begin-1,instants[0])
            if len(within)>1:
                print(name,hi,h,m,within[0],within[1])
