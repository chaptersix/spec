// Two finite raw streams may tie. Suspension can occur while reducing
// either stream, testing exclusions, or locating the raw jitter bound.
module Resume {
  pure val end = 6
  pure def first(ts:Set[int]):int = ts.fold(end, (a,b) => if(a<b) a else b)
  var left:Set[int]
  var right:Set[int]
  var excluded:Set[int]
  var cursor:int
  var phase:int
  var best:int
  var winner:int
  var rejected:int
  var limit:int

  val raw = left.union(right)
  val expected = first(raw.exclude(excluded))
  val before = raw.filter(t => t < expected)
  val nextRaw = first(raw.filter(t => t > expected))
  val limited = limit > 0 and before.size() >= limit
  val remaining = raw.filter(t => t > cursor)
  action init = {
    nondet a = 0.to(5).powerset().oneOf()
    nondet b = 0.to(5).powerset().oneOf()
    nondet x = 0.to(5).powerset().oneOf()
    nondet cap = 0.to(4).oneOf()
    all {left'=a, right'=b, excluded'=x, limit'=cap, cursor'= -1, phase'=0, best'=end, winner'=end, rejected'=0}
  }

  // 0 and 1 reduce the sources, 2 tests the winner, 3 is terminal.
  // During lookahead even an excluded raw event constrains jitter.
  action step = {
    nondet choice = 0.to(3).oneOf()
    val work = choice != 0 and phase < 3
    val test = work and phase == 2 and winner == end and best < end
    val reject = test and excluded.contains(best)
    val stop = limit > 0 and rejected+1 >= limit
    all {
      left'=left, right'=right, excluded'=excluded, limit'=limit,
      cursor'= if (test) best else cursor,
      rejected'= if (reject) rejected+1 else rejected,
      winner'= if (test and not(reject)) best else winner,
      best'= if (not(work)) best
             else if (phase==0) first(left.intersect(remaining))
             else if (phase==1) first(right.intersect(remaining).union(Set(best)))
             else best,
      phase'= if (not(work)) phase else if (phase<2) phase+1
              else if (not(test) or (reject and stop)) 3 else 0
    }
  }

  val correct = and {
    winner==end or winner==expected,
    rejected==before.filter(t => t<=cursor).size(),
    phase!=2 or best==first(remaining),
    phase!=3 or (if (limited) winner==end and rejected==limit
                 else winner==expected and best==nextRaw and rejected==before.size())
  }
}
