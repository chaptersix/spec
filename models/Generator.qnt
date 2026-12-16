module Generator {
  // Three nominal starts at 0,4,8. Each has a two-tick jitter.
  pure val starts = Set(0,4,8)
  var now: int
  var cursor: int
  var ledger: Set[int]
  var paused: bool
  var skipped: Set[int]
  var version: int
  var manual: Set[int]
  action init = all {now'=0,cursor'= -1,ledger'=Set(),skipped'=Set(),paused'=false,version'=1,manual'=Set()}
  val due = starts.filter(t => t > cursor and t+2 <= now)
  val preview = starts.filter(t => t > cursor and t+2 > now)
  action step = {
    nondet op = Set("tick","wake","retry","patch","toggle","migrate","backfill").oneOf()
    nondet id = starts.oneOf()
    val process = op=="wake" or op=="retry" or op=="toggle"
    all {
      now'=if (op=="tick" and now<12) now+1 else now,
      cursor'=if (process) due.fold(cursor,(a,b)=>if (a>b) a else b) else cursor,
      ledger'=if (process and not(paused)) ledger.union(due) else ledger,
      skipped'=if (process and paused) skipped.union(due) else skipped,
      paused'=if (op=="toggle") not(paused) else paused,
      version'=if (op=="migrate") 3-version else version,
      manual'=if (op=="backfill") manual.union(Set(id)) else manual
    }
  }
  val correct = and {
    ledger.intersect(skipped)==Set(),
    ledger.union(skipped)==starts.filter(t=>t<=cursor),
    preview==starts.filter(t=>t+2>now),
    ledger.union(skipped).union(due).union(preview)==starts,
    manual.subseteq(starts)
  }
}
