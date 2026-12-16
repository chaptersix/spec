module Calendar {
  // An eight-tick timeline with a forward gap and repeated local ticks.
  pure def wall(t: int): int = if (t < 2) t else if (t < 5) t + 2 else t
  pure val domain = 0.to(7)
  pure def first(xs: Set[int], cursor: int): int =
    xs.filter(t => t > cursor).fold(8, (a,b) => if (a < b) a else b)
  pure def delta(t: int, p: int, d: int): int =
    if ((p - t) % d == 0) d else ((p - t) % d + d) % d
  run intervalTest = 1.to(12).forall(d => 0.to(d-1).forall(p =>
    (-2).to(16).forall(t => {
      val n = t + delta(t,p,d)
      and {n > t, (n-p) % d == 0, (t+1).to(n-1).forall(x => (x-p) % d != 0)}
    })))
  run transitionTest = and {
    domain.filter(t => wall(t) == 3) == Set(),
    domain.filter(t => wall(t) == 5) == Set(3,5),
    domain.filter(t => wall(t) == 6) == Set(4,6)
  }
  // Same offset on each piece. Search shifted local coordinates, then map back.
  run partitionTest = 0.to(9).forall(h => (-1).to(7).forall(c => {
    val candidates = Set(h,h-2).filter(t =>
      (t >= 0 and t < 2 and t == h) or
      (t >= 2 and t < 5 and t == h-2) or
      (t >= 5 and t < 8 and t == h))
    first(candidates,c) == first(domain.filter(t => wall(t)==h),c)
  }))

  var left: Set[int]
  var right: Set[int]
  var excluded: Set[int]
  var cursor: int
  var a: int
  var b: int
  var emitted: Set[int]
  action init = {
    nondet l = domain.powerset().oneOf()
    nondet r = domain.powerset().oneOf()
    nondet x = domain.powerset().oneOf()
    all {left'=l,right'=r,excluded'=x,cursor'= -1,a'=first(l,-1),b'=first(r,-1),emitted'=Set()}
  }
  val earliest = if (a < b) a else b
  action step = all {
    left'=left,right'=right,excluded'=excluded,
    cursor'=earliest,
    a'=if (a==earliest) first(left,earliest) else a,
    b'=if (b==earliest) first(right,earliest) else b,
    emitted'=if (earliest==8 or excluded.contains(earliest)) emitted else emitted.union(Set(earliest))
  }
  val correct = and {
    earliest == first(left.union(right),cursor),
    emitted == left.union(right).exclude(excluded).filter(t => t <= cursor)
  }
}
